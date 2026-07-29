package orchestrator

import (
	"context"
	"errors"
	"testing"

	"github.com/sumittiware/code-minions/internal/config"
	"github.com/sumittiware/code-minions/internal/domain"
	"github.com/sumittiware/code-minions/internal/queue"
	"github.com/sumittiware/code-minions/internal/storage"
	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// failingNode stands in for any node that returns an error.
type failingNode struct{ name string }

func (n *failingNode) Name() string { return n.name }

func (n *failingNode) Run(context.Context, *workflow.State) error {
	return errors.New("node failed")
}

func testConfig() *config.Config {
	cfg := &config.Config{}

	cfg.Storage.Driver = config.DriverMemory
	cfg.Queue.Driver = config.DriverMemory
	cfg.Sandbox.Driver = config.DriverHost

	cfg.Agent.Workers = 1
	cfg.Agent.MaxRepairIterations = 2
	cfg.Agent.NodeRetries = 1
	cfg.Agent.BranchPrefix = "minion"
	cfg.Agent.DefaultBaseBranch = "main"

	return cfg
}

func testRuntime(t *testing.T, nodeName string) *Runtime {
	t.Helper()

	reg := workflow.NewRegistry()
	reg.Register(nodeName, func() workflow.Node { return &failingNode{name: nodeName} })

	return &Runtime{
		Tools:        tools.NewExecutor(tools.NewRegistry(), tools.NewPolicy()),
		NodeRegistry: reg,
		Workflow: &workflow.WorkflowConfig{
			Start: nodeName,
			Nodes: []workflow.NodeConfig{{ID: nodeName}},
		},
		Sandbox:             sandbox.NewManager(t.TempDir()),
		NodeRetries:         1,
		MaxRepairIterations: 2,
	}
}

// TestRunTaskRecordsFailure verifies a failed run is persisted as FAILED with a
// reason. Previously the worker mutated only local state, so the API reported
// PENDING no matter what happened.
func TestRunTaskRecordsFailure(t *testing.T) {
	ctx := context.Background()

	store := storage.NewMemoryStore()
	orch := New(store, queue.NewMemoryQueue(1), testConfig(), testRuntime(t, "boom"))

	task, err := orch.CreateTask(ctx, "https://github.com/acme/widget", "main", "fix it")
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	orch.runTask(ctx, task.ID)

	got, err := store.Get(ctx, task.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}

	if got.Status != domain.StatusFailed {
		t.Fatalf("status = %s, want %s", got.Status, domain.StatusFailed)
	}

	if got.Error == "" {
		t.Fatal("expected a recorded failure reason")
	}
}

// TestRunTaskSurvivesPanic ensures a panicking node fails only its own task.
// A worker runs in its own goroutine, so an unrecovered panic would kill the server.
func TestRunTaskSurvivesPanic(t *testing.T) {
	ctx := context.Background()

	reg := workflow.NewRegistry()
	reg.Register("panic_node", func() workflow.Node { return &panicNode{} })

	runtime := testRuntime(t, "panic_node")
	runtime.NodeRegistry = reg
	runtime.Workflow = &workflow.WorkflowConfig{
		Start: "panic_node",
		Nodes: []workflow.NodeConfig{{ID: "panic_node"}},
	}

	store := storage.NewMemoryStore()
	orch := New(store, queue.NewMemoryQueue(1), testConfig(), runtime)

	task, err := orch.CreateTask(ctx, "https://github.com/acme/widget", "main", "fix it")
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	// Must not propagate.
	orch.runTask(ctx, task.ID)

	got, err := store.Get(ctx, task.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}

	if got.Status != domain.StatusFailed {
		t.Fatalf("status = %s, want %s", got.Status, domain.StatusFailed)
	}
}

type panicNode struct{}

func (n *panicNode) Name() string { return "panic_node" }

func (n *panicNode) Run(context.Context, *workflow.State) error {
	var m map[string]string
	// A nil-map write, standing in for the unchecked assertions that used to
	// panic inside nodes.
	m["boom"] = "boom"
	return nil
}

// TestCreateTaskRejectsDisallowedRepo covers the allowlist gate.
func TestCreateTaskRejectsDisallowedRepo(t *testing.T) {
	cfg := testConfig()
	cfg.Git.AllowedRepos = []string{"github.com/acme"}

	orch := New(
		storage.NewMemoryStore(), queue.NewMemoryQueue(1), cfg, testRuntime(t, "boom"),
	)

	_, err := orch.CreateTask(
		context.Background(), "https://github.com/evil/widget", "main", "fix it",
	)
	if !errors.Is(err, ErrRepoNotAllowed) {
		t.Fatalf("expected ErrRepoNotAllowed, got %v", err)
	}
}

func TestCreateTaskValidatesInput(t *testing.T) {
	orch := New(
		storage.NewMemoryStore(), queue.NewMemoryQueue(1), testConfig(),
		testRuntime(t, "boom"),
	)

	ctx := context.Background()

	if _, err := orch.CreateTask(ctx, "", "main", "fix it"); err == nil {
		t.Error("expected error for missing repo")
	}

	if _, err := orch.CreateTask(
		ctx, "https://github.com/acme/widget", "main", "",
	); err == nil {
		t.Error("expected error for missing request")
	}

	if _, err := orch.CreateTask(ctx, "not-a-url", "main", "fix it"); err == nil {
		t.Error("expected error for unparseable repo")
	}
}

// TestWorkBranchIsDeterministicAndScoped checks the pushed branch is namespaced.
func TestWorkBranchIsDeterministicAndScoped(t *testing.T) {
	cfg := testConfig()
	cfg.Agent.BranchPrefix = "minion"

	orch := New(
		storage.NewMemoryStore(), queue.NewMemoryQueue(1), cfg, testRuntime(t, "boom"),
	)

	branch := orch.workBranch("0123456789abcdef")

	if branch != "minion/01234567" {
		t.Fatalf("branch = %q, want %q", branch, "minion/01234567")
	}
}
