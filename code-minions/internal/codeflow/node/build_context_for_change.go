package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/code-minions/internal/contextbuilder"
	"github.com/sumittiware/code-minions/internal/toolchain"
	"github.com/sumittiware/minioncore/workflow"
)

// BuildContextForChangeNode assembles the repository context a model call needs.
type BuildContextForChangeNode struct {
	Toolchains *toolchain.Registry
}

func (n *BuildContextForChangeNode) Name() string {
	return "build_context_for_change"
}

func (n *BuildContextForChangeNode) Run(
	ctx context.Context,
	state *workflow.State,
) error {
	execCtx, err := execContext(ctx)
	if err != nil {
		return err
	}

	// Degrades to search-only candidate selection if the toolchain is unavailable.
	tc, tcErr := toolchainFor(n.Toolchains, state, execCtx.Workspace.RepoPath())
	if tcErr != nil {
		logf(execCtx, n.Name(), "proceeding without toolchain hints: %v", tcErr)
	}

	builder := &contextbuilder.Builder{Tools: execCtx.Tools, Toolchain: tc}

	contextData, err := builder.Build(ctx, execCtx, state)
	if err != nil {
		return fmt.Errorf("build context: %w", err)
	}

	state.Set("change_context", contextData)

	logf(execCtx, n.Name(), "context prepared (%d snippets)", len(contextData.Snippets))

	return nil
}
