package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// RaisePRNode commits, pushes, and opens a pull request.
//
// Every step here is deterministic. The pull request is opened for review and is
// never merged by this service.
type RaisePRNode struct{}

func (n *RaisePRNode) Name() string {
	return "raise_pr"
}

func (n *RaisePRNode) Run(
	ctx context.Context,
	state *workflow.State,
) error {
	execCtx, err := execContext(ctx)
	if err != nil {
		return err
	}

	repo, err := state.RequireString("repo")
	if err != nil {
		return err
	}

	workBranch, err := state.RequireString("work_branch")
	if err != nil {
		return err
	}

	baseBranch, err := state.RequireString("base_branch")
	if err != nil {
		return err
	}

	title := state.String("pr_title")
	if title == "" {
		title = "Automated change"
	}

	repoPath := execCtx.Workspace.RepoPath()

	if _, err := execCtx.Tools.Run(
		ctx, state.CurrentNode, "git_commit", tools.ToolInput{
			"workspace": repoPath,
			"message":   title,
		},
	); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	pushInput := tools.ToolInput{
		"workspace": repoPath,
		"branch":    workBranch,
	}
	if execCtx.Git != nil && execCtx.Git.Token != "" {
		pushInput["token"] = execCtx.Git.Token
	}

	if _, err := execCtx.Tools.Run(
		ctx, state.CurrentNode, "git_push", pushInput,
	); err != nil {
		return fmt.Errorf("push %s: %w", workBranch, err)
	}

	res, err := execCtx.Tools.Run(
		ctx, state.CurrentNode, "create_pr", tools.ToolInput{
			"repo":  repo,
			"head":  workBranch,
			"base":  baseBranch,
			"title": title,
			"body":  state.String("pr_body"),
		},
	)
	if err != nil {
		return fmt.Errorf("create pull request: %w", err)
	}

	prURL := res.String("url")
	state.Set("pr_url", prURL)

	logf(execCtx, n.Name(), "pull request created: %s", prURL)

	return nil
}
