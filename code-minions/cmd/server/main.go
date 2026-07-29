package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sumittiware/code-minions/internal/api"
	"github.com/sumittiware/code-minions/internal/codeflow"
	"github.com/sumittiware/code-minions/internal/codetools"
	"github.com/sumittiware/code-minions/internal/config"
	"github.com/sumittiware/code-minions/internal/github"
	"github.com/sumittiware/code-minions/internal/llm"
	"github.com/sumittiware/code-minions/internal/orchestrator"
	"github.com/sumittiware/code-minions/internal/queue"
	"github.com/sumittiware/code-minions/internal/storage"
	"github.com/sumittiware/code-minions/internal/toolchain"
	corellm "github.com/sumittiware/minioncore/llm"
	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

const (
	configPath   = "configs/config.yaml"
	workflowPath = "configs/code-minion.json"

	shutdownTimeout = 15 * time.Second
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(
		context.Background(), os.Interrupt, syscall.SIGTERM,
	)
	defer stop()

	store, err := newStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()

	taskQueue, err := newQueue(cfg)
	if err != nil {
		return err
	}

	runtime, err := newRuntime(ctx, cfg)
	if err != nil {
		return err
	}

	orch := orchestrator.New(store, taskQueue, cfg, runtime)
	orch.StartWorkers(ctx, cfg.Agent.Workers)

	handler := api.New(orch)

	srv := &http.Server{
		Addr:              ":" + cfg.Server.Port,
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)

	go func() {
		log.Printf(
			"server listening on %s (sandbox=%s storage=%s queue=%s workers=%d)",
			srv.Addr, cfg.Sandbox.Driver, cfg.Storage.Driver,
			cfg.Queue.Driver, cfg.Agent.Workers,
		)

		if err := srv.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Println("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(
		context.Background(), shutdownTimeout,
	)
	defer cancel()

	return srv.Shutdown(shutdownCtx)
}

func newStore(cfg *config.Config) (storage.TaskStore, error) {
	if cfg.Storage.Driver == config.DriverMemory {
		log.Println("storage: in-memory (task history is lost on restart)")
		return storage.NewMemoryStore(), nil
	}

	return storage.NewSQLiteStore(cfg.Storage.Path)
}

func newQueue(cfg *config.Config) (queue.TaskQueue, error) {
	if cfg.Queue.Driver == config.DriverMemory {
		log.Println("queue: in-memory (queued work is lost on restart)")
		return queue.NewMemoryQueue(128), nil
	}

	return queue.NewRedisQueue(cfg.Redis.Addr()), nil
}

// newRuntime builds the immutable, process-wide dependencies of a task run.
func newRuntime(
	ctx context.Context,
	cfg *config.Config,
) (*orchestrator.Runtime, error) {

	isolated, err := newIsolatedRunner(ctx, cfg)
	if err != nil {
		return nil, err
	}

	// Git needs the network and a credential, and its argv is fully controlled
	// here, so it runs on the host regardless of the sandbox driver.
	host := sandbox.NewHostRunner()

	gitToken := cfg.Git.EffectiveToken()

	var ghClient *github.Client
	if gitToken != "" {
		ghClient = github.NewClient(gitToken)
	} else {
		log.Println("warning: no git token configured; clone of private repos and pull request creation will fail")
	}

	// One registry shared by the tools and the nodes, so both resolve a repository
	// to the same commands and image.
	toolchains := toolchain.NewDefaultRegistry(sandboxImages(cfg))

	log.Printf("toolchains: %v", toolchains.Images())

	registry := tools.NewRegistry()
	codetools.RegisterDefaultTools(registry, codetools.Deps{
		Isolated:       isolated,
		Host:           host,
		GitHub:         ghClient,
		Toolchains:     toolchains,
		TestTimeout:    cfg.Sandbox.TestTimeout,
		BuildTimeout:   cfg.Sandbox.BuildTimeout,
		InstallTimeout: cfg.Sandbox.InstallTimeout,
		MaxPatchFiles:  cfg.Agent.MaxPatchFiles,
		MaxPatchLines:  cfg.Agent.MaxPatchLines,
	})

	executor := tools.NewExecutor(registry, codeflow.NodePolicy())

	nodeRegistry := workflow.NewRegistry()
	sandboxMgr := sandbox.NewManager(cfg.Sandbox.BaseDir)

	codeflow.RegisterNodes(nodeRegistry, codeflow.Deps{
		Sandbox:             sandboxMgr,
		Toolchains:          toolchains,
		MaxRepairIterations: cfg.Agent.MaxRepairIterations,
		MaxTestIterations:   cfg.Agent.MaxTestIterations,
	})

	wf, err := workflow.LoadWorkflow(workflowPath)
	if err != nil {
		return nil, err
	}

	// Build the engine once at startup so a malformed graph fails here rather
	// than on the first task.
	if _, err := workflow.BuildEngine(wf, nodeRegistry); err != nil {
		return nil, err
	}

	return &orchestrator.Runtime{
		Tools:                  executor,
		NodeRegistry:           nodeRegistry,
		Workflow:               wf,
		Sandbox:                sandboxMgr,
		LLM:                    newLLM(cfg),
		GitToken:               gitToken,
		NodeRetries:            cfg.Agent.NodeRetries,
		RetrySkip:              codeflow.RetrySkipNodes(),
		MaxRepairIterations:    cfg.Agent.MaxRepairIterations,
		RetainFailedWorkspaces: cfg.Sandbox.RetainFailed,
	}, nil
}

// newIsolatedRunner builds the runner used for repository code and model-authored
// changes.
func newIsolatedRunner(
	ctx context.Context,
	cfg *config.Config,
) (sandbox.Runner, error) {

	if cfg.Sandbox.Driver == config.DriverHost {
		log.Println(
			"warning: sandbox.driver=host — repository code and generated patches " +
				"run on this machine with this process's privileges",
		)
		return sandbox.NewHostRunner(), nil
	}

	runner := sandbox.NewDockerRunner(sandbox.DockerConfig{
		Image:       cfg.Sandbox.Image,
		Memory:      cfg.Sandbox.Memory,
		CPUs:        cfg.Sandbox.CPUs,
		PidsLimit:   cfg.Sandbox.PidsLimit,
		CacheVolume: "code-minions-gomodcache",
	})

	// Fail at boot rather than on the first task if the daemon is unreachable.
	if err := runner.Available(ctx); err != nil {
		return nil, err
	}

	return runner, nil
}

// sandboxImages resolves the per-language image map, falling back to the single
// configured image for any language without its own entry — so existing single-image
// configs keep working unchanged.
func sandboxImages(cfg *config.Config) map[string]string {
	images := make(map[string]string, len(cfg.Sandbox.Images))
	for lang, img := range cfg.Sandbox.Images {
		images[lang] = img
	}

	if cfg.Sandbox.Image != "" {
		for _, lang := range []string{toolchain.NameGo, toolchain.NamePython} {
			if images[lang] == "" {
				images[lang] = cfg.Sandbox.Image
			}
		}
	}

	return images
}

func newLLM(cfg *config.Config) corellm.Client {
	key := cfg.LLM.EffectiveAPIKey()
	if key == "" {
		log.Println("warning: no LLM API key configured; using stub client")
		return &llm.Stub{}
	}

	return llm.NewOpenAI(key, cfg.LLM.Model)
}
