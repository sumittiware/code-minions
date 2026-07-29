package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// CloneRepoNode clones the target repository and checks out the working branch
// the agent will commit to.
type CloneRepoNode struct{}

func (n *CloneRepoNode) Name() string {
	return "clone_repo"
}

func (n *CloneRepoNode) Run(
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

	baseBranch := state.String("base_branch")
	workBranch, err := state.RequireString("work_branch")
	if err != nil {
		return err
	}

	cloneInput := tools.ToolInput{
		"repo": repo,
		"path": execCtx.Workspace.RepoPath(),
	}
	if baseBranch != "" {
		cloneInput["branch"] = baseBranch
	}
	if execCtx.Git != nil && execCtx.Git.Token != "" {
		cloneInput["token"] = execCtx.Git.Token
	}

	if _, err := execCtx.Tools.Run(
		ctx, state.CurrentNode, "git_clone", cloneInput,
	); err != nil {
		return fmt.Errorf("clone %s: %w", repo, err)
	}

	// Commit onto a dedicated branch so the base branch is never written to.
	if _, err := execCtx.Tools.Run(
		ctx, state.CurrentNode, "git_checkout_branch", tools.ToolInput{
			"workspace": execCtx.Workspace.RepoPath(),
			"branch":    workBranch,
		},
	); err != nil {
		return fmt.Errorf("checkout %s: %w", workBranch, err)
	}

	logf(execCtx, n.Name(), "cloned %s and checked out %s", repo, workBranch)

	return nil
}
