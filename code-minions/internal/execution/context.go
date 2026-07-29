package execution

import (
	"context"

	"github.com/sumittiware/code-minions/internal/agentlog"
	"github.com/sumittiware/minioncore/llm"
	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
)

type contextKey struct{}

// GitCredentials holds credentials used for git clone/push.
type GitCredentials struct {
	Token string // GitHub PAT or similar; used for HTTPS auth
}

// ExecutionContext holds app-specific dependencies for workflow nodes.
type ExecutionContext struct {
	Tools     *tools.Executor
	LLM       llm.Client
	Workspace *sandbox.Workspace
	Logger    *agentlog.Logger
	Git       *GitCredentials // optional; used by git_clone / git_push for authenticated operations
}

// WithContext returns a context that carries e. Use ExecutionContextFrom to retrieve it.
func (e *ExecutionContext) WithContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, contextKey{}, e)
}

// ExecutionContextFrom returns the ExecutionContext stored in ctx, or nil.
func ExecutionContextFrom(ctx context.Context) *ExecutionContext {
	v := ctx.Value(contextKey{})
	if v == nil {
		return nil
	}
	return v.(*ExecutionContext)
}
