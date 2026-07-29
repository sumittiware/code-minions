package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// BuildCheckNode runs the toolchain's fast pre-test check before the suite.
//
// This is the cheap rung of the feedback ladder: a patch that does not compile or parse
// is rejected in seconds and routed to repair, instead of spending a full test cycle to
// learn the same thing. Languages without such a step (the tool reports a skip) pass
// through, so the graph does not need per-language shapes.
type BuildCheckNode struct{}

func (n *BuildCheckNode) Name() string {
	return "build_check"
}

func (n *BuildCheckNode) Run(
	ctx context.Context,
	state *workflow.State,
) error {
	execCtx, err := execContext(ctx)
	if err != nil {
		return err
	}

	name, err := state.RequireString(KeyToolchain)
	if err != nil {
		return fmt.Errorf("toolchain not detected: %w", err)
	}

	res, err := execCtx.Tools.Run(
		ctx, state.CurrentNode, "build_check", tools.ToolInput{
			"workspace": execCtx.Workspace.RepoPath(),
			"toolchain": name,
		},
	)
	if err != nil {
		return fmt.Errorf("build_check: %w", err)
	}

	success := res.Bool("success")

	if res.Bool("skipped") {
		state.Set("build_passed", true)
		logf(execCtx, n.Name(), "skipped: %s", res.String("output"))
		return nil
	}

	output := res.String("output")

	// Compiler output is the repair node's input, so it lands in the same state key
	// the test output uses.
	state.Set("build_passed", success)
	state.Set("test_output", output)

	if !success {
		logf(execCtx, n.Name(), "pre-test check failed")
		return fmt.Errorf("build failed")
	}

	logf(execCtx, n.Name(), "pre-test check passed")

	return nil
}
