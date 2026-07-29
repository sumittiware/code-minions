package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/code-minions/internal/contextbuilder"
	"github.com/sumittiware/code-minions/internal/toolchain"
	"github.com/sumittiware/minioncore/workflow"
)

// CodeRepairNode revises the implementation after a failing build or test run.
//
// This is the green-phase repair loop: the engine routes here when build_check or
// run_tests fails, and this node bounds how many times that can happen. It is
// distinct from the transient retry middleware, which re-runs a single node after an
// infrastructure blip, and from the red-phase loop owned by write_tests.
type CodeRepairNode struct {
	// MaxIterations caps repair attempts. Zero falls back to the state's
	// MaxRetries so a misconfigured node cannot loop forever.
	MaxIterations int

	// Toolchains supplies the language-specific failure-output parsing used to pick
	// which files to show the model.
	Toolchains *toolchain.Registry
}

func (n *CodeRepairNode) Name() string {
	return "code_repair"
}

func (n *CodeRepairNode) Run(
	ctx context.Context,
	state *workflow.State,
) error {
	limit := n.MaxIterations
	if limit <= 0 {
		limit = state.MaxRetries
	}

	if state.RetryCount >= limit {
		return fmt.Errorf(
			"repair gave up after %d iteration(s)", state.RetryCount,
		)
	}

	state.RetryCount++

	return n.repairIteration(ctx, state)
}

func (n *CodeRepairNode) repairIteration(
	ctx context.Context,
	state *workflow.State,
) error {
	execCtx, err := execContext(ctx)
	if err != nil {
		return err
	}

	logf(execCtx, n.Name(), "repair iteration %d", state.RetryCount)

	// A missing toolchain must not sink the repair: the builder degrades to
	// search-only candidate selection.
	tc, tcErr := toolchainFor(n.Toolchains, state, execCtx.Workspace.RepoPath())
	if tcErr != nil {
		logf(execCtx, n.Name(), "proceeding without toolchain hints: %v", tcErr)
	}

	builder := &contextbuilder.Builder{Tools: execCtx.Tools, Toolchain: tc}

	// Rebuild context so the model sees the failure output from this attempt
	// rather than the state of the tree before the last patch.
	contextData, err := builder.Build(ctx, execCtx, state)
	if err != nil {
		return fmt.Errorf("build repair context: %w", err)
	}

	state.Set("change_context", contextData)

	patch, err := execCtx.LLM.Complete(ctx, contextbuilder.BuildPrompt(contextData))
	if err != nil {
		return fmt.Errorf("code_repair: %w", err)
	}

	state.Set("patch", patch)

	if execCtx.Logger != nil {
		execCtx.Logger.Patch(state.RetryCount, patch)
	}

	return applyPatch(ctx, execCtx, state, phaseGreen, patch)
}
