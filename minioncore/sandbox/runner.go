package sandbox

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"time"
)

// DefaultTimeout applies when an ExecRequest leaves Timeout unset.
const DefaultTimeout = 5 * time.Minute

// ExecRequest describes a command to run against a task workspace.
type ExecRequest struct {
	// Workspace is the host path to the task's working directory. It is the
	// command's working directory, and for isolated runners the only writable
	// path the command can see.
	Workspace string

	// Argv is the command and its arguments. It is never passed through a shell.
	Argv []string

	// Network requests outbound network access. Isolated runners deny it by
	// default, so only commands that genuinely need the network (git fetch,
	// git push) should set it.
	Network bool

	// Timeout bounds the run; DefaultTimeout is used when zero.
	Timeout time.Duration

	// Env holds additional KEY=VALUE entries for the command.
	Env []string

	// Image optionally overrides the runner's default container image, so a caller
	// can select an environment per command (for example a different language
	// toolchain) without needing a separate runner instance. Runners that do not
	// containerize ignore it.
	Image string
}

// ExecResult is the outcome of a command.
//
// A command that runs to completion with a non-zero status is a successful Exec
// returning a non-zero ExitCode, not an error. Callers decide what a given exit
// code means: `go test` exiting 1 means tests failed, `grep` exiting 1 means no
// matches, and only one of those is a problem.
type ExecResult struct {
	Output   string
	ExitCode int
	TimedOut bool
}

// Success reports whether the command exited zero.
func (r ExecResult) Success() bool { return r.ExitCode == 0 }

// Runner executes commands against a workspace.
//
// Implementations differ in how much they isolate the command from the host; see
// HostRunner and DockerRunner.
type Runner interface {
	Exec(ctx context.Context, req ExecRequest) (ExecResult, error)
}

// HostRunner runs commands directly on the host with no isolation.
//
// Use it for commands whose argv this service fully controls and which need host
// credentials or network (git clone, git push), and for local development. Do not
// use it to execute repository code or model-authored changes; that is what
// DockerRunner is for.
type HostRunner struct{}

func NewHostRunner() *HostRunner { return &HostRunner{} }

func (r *HostRunner) Exec(
	ctx context.Context,
	req ExecRequest,
) (ExecResult, error) {

	if len(req.Argv) == 0 {
		return ExecResult{}, errors.New("exec: empty argv")
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, req.Argv[0], req.Argv[1:]...)
	cmd.Dir = req.Workspace

	if len(req.Env) > 0 {
		cmd.Env = append(cmd.Environ(), req.Env...)
	}

	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	err := cmd.Run()

	return resultFrom(buf.String(), err, runCtx)
}

// resultFrom converts an exec error into an ExecResult, distinguishing a non-zero
// exit (expected, reported via ExitCode) from a failure to run at all.
func resultFrom(output string, err error, runCtx context.Context) (ExecResult, error) {
	res := ExecResult{Output: output}

	if err == nil {
		return res, nil
	}

	timedOut := errors.Is(runCtx.Err(), context.DeadlineExceeded)

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		res.TimedOut = timedOut

		// A killed process reports -1; surface a definite non-zero code.
		if res.ExitCode < 0 {
			res.ExitCode = 124
		}

		return res, nil
	}

	if timedOut {
		res.ExitCode = 124
		res.TimedOut = true
		return res, nil
	}

	return res, err
}
