package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// InstallDepsNode fetches the repository's dependencies.
//
// This is the only node whose tool runs with network access, and it is a separate step
// precisely so that the build, test, and repair steps after it can stay offline.
// Dependency resolution genuinely needs the network; executing a repository's test
// suite does not, and that is the reach worth denying.
//
// For toolchains that resolve dependencies as part of building (Go), the tool reports a
// skip and this node passes through, keeping the graph shape the same across languages.
type InstallDepsNode struct{}

func (n *InstallDepsNode) Name() string {
	return "install_deps"
}

func (n *InstallDepsNode) Run(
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
		ctx, state.CurrentNode, "install_deps", tools.ToolInput{
			"workspace": execCtx.Workspace.RepoPath(),
			"toolchain": name,
		},
	)
	if err != nil {
		return fmt.Errorf("install dependencies: %w", err)
	}

	if res.Bool("skipped") {
		logf(execCtx, n.Name(), "no install step needed: %s", res.String("output"))
		return nil
	}

	logf(execCtx, n.Name(), "dependencies installed")

	return nil
}
