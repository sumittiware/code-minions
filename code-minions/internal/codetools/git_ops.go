package codetools

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
)

const (
	defaultGitTimeout  = 2 * time.Minute
	defaultPushTimeout = 5 * time.Minute

	// The identity attached to agent commits, so provenance is visible in git
	// history and not just in the pull request body.
	commitAuthorName  = "code-minions"
	commitAuthorEmail = "code-minions@users.noreply.github.com"
)

// validRefName guards branch names built from task data before they reach git.
var validRefName = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)

// GitBranchTool creates and checks out a branch in the workspace.
type GitBranchTool struct {
	Runner  sandbox.Runner
	Timeout time.Duration
}

func (t *GitBranchTool) Name() string {
	return "git_checkout_branch"
}

func (t *GitBranchTool) RequiredCapability() tools.Capability {
	return tools.CapGitWrite
}

func (t *GitBranchTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	workspace, err := stringInput(input, "workspace")
	if err != nil {
		return nil, err
	}

	branch, err := stringInput(input, "branch")
	if err != nil {
		return nil, err
	}

	if !validRefName.MatchString(branch) {
		return nil, fmt.Errorf("invalid branch name %q", branch)
	}

	res, err := t.exec(ctx, workspace, defaultGitTimeout,
		"git", "checkout", "-b", branch)
	if err != nil {
		return nil, err
	}

	if !res.Success() {
		return nil, &toolError{
			tool: t.Name(), code: res.ExitCode,
			output: truncateTail(res.Output, 20),
		}
	}

	return tools.ToolOutput{"branch": branch}, nil
}

// GitCommitTool stages all changes in the workspace and commits them.
type GitCommitTool struct {
	Runner  sandbox.Runner
	Timeout time.Duration
}

func (t *GitCommitTool) Name() string {
	return "git_commit"
}

func (t *GitCommitTool) RequiredCapability() tools.Capability {
	return tools.CapGitWrite
}

func (t *GitCommitTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	workspace, err := stringInput(input, "workspace")
	if err != nil {
		return nil, err
	}

	message, err := stringInput(input, "message")
	if err != nil {
		return nil, err
	}

	if res, err := t.exec(ctx, workspace, defaultGitTimeout,
		"git", "add", "-A"); err != nil {
		return nil, err
	} else if !res.Success() {
		return nil, &toolError{
			tool: t.Name(), code: res.ExitCode,
			output: truncateTail(res.Output, 20),
		}
	}

	// Refuse to create an empty commit: it would produce a pull request with no
	// changes, which is worse than a clear failure.
	diff, err := t.exec(ctx, workspace, defaultGitTimeout,
		"git", "diff", "--cached", "--quiet")
	if err != nil {
		return nil, err
	}
	if diff.Success() {
		return nil, fmt.Errorf("nothing to commit: patch produced no changes")
	}

	res, err := t.exec(ctx, workspace, defaultGitTimeout,
		"git",
		"-c", "user.name="+commitAuthorName,
		"-c", "user.email="+commitAuthorEmail,
		"commit", "-m", message,
	)
	if err != nil {
		return nil, err
	}

	if !res.Success() {
		return nil, &toolError{
			tool: t.Name(), code: res.ExitCode,
			output: truncateTail(res.Output, 20),
		}
	}

	sha, _ := t.exec(ctx, workspace, defaultGitTimeout,
		"git", "rev-parse", "HEAD")

	return tools.ToolOutput{
		"output": truncateTail(res.Output, 20),
		"sha":    trimOutput(sha.Output),
	}, nil
}

// GitPushTool pushes the current branch to the remote.
type GitPushTool struct {
	Runner  sandbox.Runner
	Timeout time.Duration
}

func (t *GitPushTool) Name() string {
	return "git_push"
}

func (t *GitPushTool) RequiredCapability() tools.Capability {
	return tools.CapGitWrite
}

func (t *GitPushTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	workspace, err := stringInput(input, "workspace")
	if err != nil {
		return nil, err
	}

	branch, err := stringInput(input, "branch")
	if err != nil {
		return nil, err
	}

	if !validRefName.MatchString(branch) {
		return nil, fmt.Errorf("invalid branch name %q", branch)
	}

	token := optStringInput(input, "token", "")

	timeout := t.Timeout
	if timeout <= 0 {
		timeout = defaultPushTimeout
	}

	// Push needs the network and the credential, so it runs on the host for the
	// same reason as clone.
	res, err := t.Runner.Exec(ctx, sandbox.ExecRequest{
		Workspace: workspace,
		Argv:      []string{"git", "push", "--set-upstream", "origin", branch},
		Network:   true,
		Timeout:   timeout,
	})
	if err != nil {
		return nil, fmt.Errorf("git push: %w", err)
	}

	if !res.Success() {
		return nil, &toolError{
			tool: t.Name(), code: res.ExitCode,
			output: redactToken(truncateTail(res.Output, 20), token),
		}
	}

	return tools.ToolOutput{
		"output": redactToken(res.Output, token),
		"branch": branch,
	}, nil
}

// exec runs a git subcommand through the tool's runner.
func (t *GitBranchTool) exec(
	ctx context.Context, workspace string, timeout time.Duration, argv ...string,
) (sandbox.ExecResult, error) {
	return runGitVia(ctx, t.Runner, workspace, pick(t.Timeout, timeout), argv...)
}

func (t *GitCommitTool) exec(
	ctx context.Context, workspace string, timeout time.Duration, argv ...string,
) (sandbox.ExecResult, error) {
	return runGitVia(ctx, t.Runner, workspace, pick(t.Timeout, timeout), argv...)
}

// runGitVia executes a local git command (no network) through a runner.
func runGitVia(
	ctx context.Context,
	runner sandbox.Runner,
	workspace string,
	timeout time.Duration,
	argv ...string,
) (sandbox.ExecResult, error) {

	res, err := runner.Exec(ctx, sandbox.ExecRequest{
		Workspace: workspace,
		Argv:      argv,
		Network:   false,
		Timeout:   timeout,
	})
	if err != nil {
		return res, fmt.Errorf("%v: %w", argv, err)
	}

	return res, nil
}

func pick(configured, fallback time.Duration) time.Duration {
	if configured > 0 {
		return configured
	}
	return fallback
}

func trimOutput(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}
