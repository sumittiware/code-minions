// Package node holds the workflow nodes for the code-minions pipeline.
//
// Nodes fall into two kinds, following the same split Stripe describes for their
// minion blueprints: deterministic nodes (clone, build, test, commit, push) that
// run fixed commands, and agentic nodes (planner, engineer, code_repair,
// write_pr_description) that call an LLM. Keeping the deterministic work out of
// the model's hands is what makes runs reproducible and cheap.
package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/code-minions/internal/execution"
)

// execContext returns the execution context, requiring an initialized workspace.
func execContext(ctx context.Context) (*execution.ExecutionContext, error) {
	execCtx := execution.ExecutionContextFrom(ctx)
	if execCtx == nil {
		return nil, fmt.Errorf("execution context missing")
	}

	if execCtx.Workspace == nil {
		return nil, fmt.Errorf("workspace not initialized")
	}

	return execCtx, nil
}

// logf records a node event when a logger is attached.
func logf(execCtx *execution.ExecutionContext, node, format string, args ...any) {
	if execCtx == nil || execCtx.Logger == nil {
		return
	}
	execCtx.Logger.Log(node, fmt.Sprintf(format, args...))
}
