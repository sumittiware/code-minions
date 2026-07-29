package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// RunTestsNode runs the repository's test suite.
//
// A failing suite is reported as an error so the engine follows this node's
// on_failure transition into repair. The node is excluded from retry middleware:
// re-running an unchanged tree cannot produce a different result.
type RunTestsNode struct{}

func (n *RunTestsNode) Name() string {
	return "run_tests"
}

func (n *RunTestsNode) Run(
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
		ctx, state.CurrentNode, "run_tests", tools.ToolInput{
			"workspace": execCtx.Workspace.RepoPath(),
			"toolchain": name,
		},
	)
	if err != nil {
		return fmt.Errorf("run_tests: %w", err)
	}

	success := res.Bool("success")
	output := res.String("output")

	state.Set("tests_passed", success)
	state.Set("test_output", output)

	if execCtx.Logger != nil {
		execCtx.Logger.Test(state.RetryCount, success, output)
	}

	if !success {
		logf(execCtx, n.Name(), "tests failed")
		return fmt.Errorf("tests failed")
	}

	logf(execCtx, n.Name(), "tests passed")

	return nil
}
