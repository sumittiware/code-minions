package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// containerWorkdir is where the task workspace is mounted inside the container.
const containerWorkdir = "/workspace"

// DockerConfig configures a DockerRunner.
type DockerConfig struct {
	// Image is the container image commands run in. It must contain the toolchain
	// the commands need (for Go work, a golang image).
	Image string

	// Memory and CPUs are docker resource limits (e.g. "2g", "2").
	Memory string
	CPUs   string

	// PidsLimit caps process count, bounding fork bombs.
	PidsLimit int

	// CacheVolume is an optional named docker volume mounted at the module cache
	// path, so dependencies are not re-downloaded on every run.
	CacheVolume string

	// ModCachePath is where CacheVolume is mounted inside the container.
	ModCachePath string

	// DockerBinary overrides the docker executable name.
	DockerBinary string
}

// DockerRunner executes commands inside a throwaway container.
//
// This is the isolation boundary for untrusted work: a cloned repository's test
// suite and a model-authored patch are both arbitrary code, and running them
// directly on the host would give them the service's filesystem, network, and
// credentials. The container gets the workspace and nothing else, and by default
// no network at all.
type DockerRunner struct {
	cfg  DockerConfig
	host *HostRunner
}

func NewDockerRunner(cfg DockerConfig) *DockerRunner {
	if cfg.Image == "" {
		cfg.Image = "golang:1.25"
	}
	if cfg.DockerBinary == "" {
		cfg.DockerBinary = "docker"
	}
	if cfg.ModCachePath == "" {
		cfg.ModCachePath = "/go/pkg/mod"
	}

	return &DockerRunner{cfg: cfg, host: NewHostRunner()}
}

func (r *DockerRunner) Exec(
	ctx context.Context,
	req ExecRequest,
) (ExecResult, error) {

	if len(req.Argv) == 0 {
		return ExecResult{}, errors.New("exec: empty argv")
	}

	if req.Workspace == "" {
		return ExecResult{}, errors.New("exec: docker runner requires a workspace")
	}

	abs, err := absPath(req.Workspace)
	if err != nil {
		return ExecResult{}, err
	}

	if _, err := os.Stat(abs); err != nil {
		return ExecResult{}, fmt.Errorf("exec: workspace %s: %w", abs, err)
	}

	args := []string{
		"run", "--rm",
		"--workdir", containerWorkdir,
		"--volume", abs + ":" + containerWorkdir,
	}

	// Deny network unless the command explicitly needs it. Nothing that executes
	// repository code should.
	if !req.Network {
		args = append(args, "--network", "none")
	}

	if r.cfg.Memory != "" {
		args = append(args, "--memory", r.cfg.Memory)
	}
	if r.cfg.CPUs != "" {
		args = append(args, "--cpus", r.cfg.CPUs)
	}
	if r.cfg.PidsLimit > 0 {
		args = append(args, "--pids-limit", strconv.Itoa(r.cfg.PidsLimit))
	}

	if r.cfg.CacheVolume != "" {
		args = append(args, "--volume", r.cfg.CacheVolume+":"+r.cfg.ModCachePath)
	}

	args = append(args,
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
	)

	// Run as the invoking user so files written into the bind mount stay owned by
	// the host user instead of root.
	if uid, gid, ok := currentUserIDs(); ok {
		args = append(args, "--user", uid+":"+gid)
		// A non-root user needs a writable HOME for build and module caches.
		args = append(args,
			"--env", "HOME="+containerWorkdir,
			"--env", "GOCACHE="+containerWorkdir+"/.cache/go-build",
		)
	}

	for _, e := range req.Env {
		args = append(args, "--env", e)
	}

	image := r.cfg.Image
	if req.Image != "" {
		image = req.Image
	}

	args = append(args, image)
	args = append(args, req.Argv...)

	// The docker CLI itself runs on the host; the isolation comes from the flags.
	// Timeout is enforced here so a hung container cannot wedge a worker.
	return r.host.Exec(ctx, ExecRequest{
		Argv:    append([]string{r.cfg.DockerBinary}, args...),
		Timeout: req.Timeout,
		Network: true,
	})
}

// Available reports whether the docker daemon can be reached.
//
// Called at startup so a missing or stopped daemon is a clear boot-time error
// rather than a failure on the first task.
func (r *DockerRunner) Available(ctx context.Context) error {
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	res, err := r.host.Exec(checkCtx, ExecRequest{
		Argv:    []string{r.cfg.DockerBinary, "info", "--format", "{{.ServerVersion}}"},
		Network: true,
		Timeout: 15 * time.Second,
	})
	if err != nil {
		return fmt.Errorf("docker not usable: %w", err)
	}

	if !res.Success() {
		return fmt.Errorf("docker not usable: %s", res.Output)
	}

	return nil
}

func absPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("resolve path %s: %w", p, err)
	}
	return abs, nil
}

func currentUserIDs() (string, string, bool) {
	uid := os.Getuid()
	gid := os.Getgid()

	// Windows reports -1; skip the flag there.
	if uid < 0 || gid < 0 {
		return "", "", false
	}

	return strconv.Itoa(uid), strconv.Itoa(gid), true
}
