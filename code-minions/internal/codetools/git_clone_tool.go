package codetools

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
)

const defaultCloneTimeout = 5 * time.Minute

// GitCloneTool clones the target repository into the task workspace.
//
// Clone runs on the host rather than in the isolated runner: it needs network
// access and the git credential, and its argv is fully controlled by this
// service. Repository code is fetched here, never executed.
type GitCloneTool struct {
	Runner  sandbox.Runner
	Timeout time.Duration
}

func (t *GitCloneTool) Name() string {
	return "git_clone"
}

func (t *GitCloneTool) RequiredCapability() tools.Capability {
	return tools.CapRepoClone
}

func (t *GitCloneTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	repo, err := stringInput(input, "repo")
	if err != nil {
		return nil, err
	}

	path, err := stringInput(input, "path")
	if err != nil {
		return nil, err
	}

	branch := optStringInput(input, "branch", "")
	token := optStringInput(input, "token", "")

	cloneURL := repo
	if token != "" && isHTTPURL(repo) {
		cloneURL = injectTokenIntoURL(repo, token)
	}

	argv := []string{"git", "clone"}
	if branch != "" {
		argv = append(argv, "--branch", branch)
	}
	argv = append(argv, "--", cloneURL, path)

	timeout := t.Timeout
	if timeout <= 0 {
		timeout = defaultCloneTimeout
	}

	res, err := t.Runner.Exec(ctx, sandbox.ExecRequest{
		// Clone populates the workspace, so it cannot run from inside it.
		Workspace: "",
		Argv:      argv,
		Network:   true,
		Timeout:   timeout,
	})
	if err != nil {
		return nil, fmt.Errorf("git clone: %w", err)
	}

	if !res.Success() {
		return nil, &toolError{
			tool:   t.Name(),
			code:   res.ExitCode,
			output: redactToken(truncateTail(res.Output, 20), token),
		}
	}

	return tools.ToolOutput{
		"output": redactToken(res.Output, token),
		"branch": branch,
	}, nil
}

func isHTTPURL(raw string) bool {
	return strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://")
}

// injectTokenIntoURL embeds a token for HTTPS git
// (e.g. https://x-access-token:TOKEN@github.com/owner/repo).
func injectTokenIntoURL(rawURL, token string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	u.User = url.UserPassword("x-access-token", token)
	return u.String()
}

// redactToken strips a credential out of command output before it is logged or
// placed in an LLM prompt.
func redactToken(output, token string) string {
	if token == "" {
		return output
	}
	return strings.ReplaceAll(output, token, "***")
}
