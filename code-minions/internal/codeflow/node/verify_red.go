package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/code-minions/internal/toolchain"
	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// KeyRedRejection carries why a red-phase attempt was rejected, so the retry is
// informed rather than a blind re-roll.
const KeyRedRejection = "red_rejection"

// VerifyRedNode asserts the tests fail before any implementation is written.
//
// This is the checkpoint that makes test-driven development mean something in an
// automated pipeline. Without it an agent can write a vacuous test, watch it pass, and
// produce a pull request that demonstrates nothing. Because it is pure verification it
// is deterministic: no model is consulted, only the toolchain.
//
// What counts as a legitimate failure is language-specific, so the classification is
// delegated to the resolved toolchain rather than hardcoded here.
type VerifyRedNode struct {
	Toolchains *toolchain.Registry
}

func (n *VerifyRedNode) Name() string {
	return "verify_red"
}

func (n *VerifyRedNode) Run(
	ctx context.Context,
	state *workflow.State,
) error {
	execCtx, err := execContext(ctx)
	if err != nil {
		return err
	}

	tc, err := toolchainFor(n.Toolchains, state, execCtx.Workspace.RepoPath())
	if err != nil {
		return err
	}

	res, err := execCtx.Tools.Run(
		ctx, state.CurrentNode, "run_tests", tools.ToolInput{
			"workspace": execCtx.Workspace.RepoPath(),
			"toolchain": tc.Name,
		},
	)
	if err != nil {
		return fmt.Errorf("verify_red: %w", err)
	}

	passed := res.Bool("success")
	output := res.String("output")

	// The failing output is the specification the implementation must satisfy.
	state.Set("test_output", output)

	if execCtx.Logger != nil {
		execCtx.Logger.Test(state.Int(KeyTestAttempts), passed, output)
	}

	verdict, reason := tc.ClassifyRed(passed, output)

	if verdict == toolchain.RedValid {
		state.Set(KeyRedRejection, "")
		state.Set("red_verified", true)

		logf(execCtx, n.Name(), "red confirmed (%s): %s", tc.Language, reason)

		return nil
	}

	state.Set(KeyRedRejection, reason)
	state.Set("red_verified", false)

	logf(execCtx, n.Name(), "red not confirmed (%s): %s", verdict, reason)

	return fmt.Errorf("red phase not satisfied: %s", reason)
}
