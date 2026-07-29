package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/code-minions/internal/agentlog"
	"github.com/sumittiware/code-minions/internal/execution"
	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/workflow"
)

// SetupWorkspaceNode creates the isolated directory this task works in.
type SetupWorkspaceNode struct {
	Manager *sandbox.Manager
}

func (n *SetupWorkspaceNode) Name() string {
	return "setup_workspace"
}

func (n *SetupWorkspaceNode) Run(
	ctx context.Context,
	state *workflow.State,
) error {
	// This node creates the workspace, so it cannot use execContext, which
	// requires one to exist already.
	execCtx := execution.ExecutionContextFrom(ctx)
	if execCtx == nil {
		return fmt.Errorf("execution context missing")
	}

	if n.Manager == nil {
		return fmt.Errorf("sandbox manager not configured")
	}

	ws, err := n.Manager.Create(state.TaskID)
	if err != nil {
		return fmt.Errorf("create workspace: %w", err)
	}

	execCtx.Workspace = ws
	execCtx.Logger = agentlog.NewLogger(ws.Path)

	state.Set("workspace", ws.Path)

	logf(execCtx, n.Name(), "workspace ready at %s", ws.Path)

	return nil
}
