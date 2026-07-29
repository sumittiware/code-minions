package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/minioncore/workflow"
)

// EngineerNode writes the implementation that makes the failing tests pass.
//
// This is the green phase. The tests authored and verified as failing in the red
// phase are the specification: this node's job is to satisfy them, not to revise
// them.
type EngineerNode struct{}

func (n *EngineerNode) Name() string {
	return "engineer"
}

func (n *EngineerNode) Run(
	ctx context.Context,
	state *workflow.State,
) error {
	execCtx, err := execContext(ctx)
	if err != nil {
		return err
	}

	task, err := state.RequireString("task")
	if err != nil {
		return err
	}

	plan, err := state.RequireString("plan")
	if err != nil {
		return err
	}

	changeContext, err := changeContextFrom(state)
	if err != nil {
		return err
	}

	prompt := fmt.Sprintf(`You are implementing %s production code to make failing tests pass.

Task:
%s

Test-first plan:
%s

The tests have already been written and confirmed to fail. Their current output:
%s

Repository structure:
%s

Relevant files:
%s

Write the minimum production code that makes these tests pass. Return a unified diff
that applies with `+"`git apply`"+` from the repository root, using a/ and b/ path
prefixes.

Rules:
- Do NOT modify the test files. They are the specification; changing them to fit the
  implementation defeats the purpose of writing them first.
- Write the simplest correct implementation that satisfies the tests. Do not add
  unrequested features.
- Do not delete or skip existing tests.
- Return ONLY the diff, with no prose and no code fences.`,
		languageOf(state),
		task,
		plan,
		orNone(state.String("test_output")),
		changeContext.RepoMap,
		formatSnippets(changeContext.Snippets),
	)

	patch, err := execCtx.LLM.Complete(ctx, prompt)
	if err != nil {
		return fmt.Errorf("engineer: %w", err)
	}

	state.Set("patch", patch)

	if execCtx.Logger != nil {
		execCtx.Logger.Patch(state.RetryCount, patch)
	}

	if err := applyPatch(ctx, execCtx, state, phaseGreen, patch); err != nil {
		return err
	}

	logf(execCtx, n.Name(), "implementation applied")

	return nil
}
