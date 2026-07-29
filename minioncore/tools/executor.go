package tools

import (
	"context"
	"fmt"
)

type Executor struct {
	registry *Registry
	policy   *Policy
}

func NewExecutor(r *Registry, p *Policy) *Executor {
	return &Executor{registry: r, policy: p}
}

func (e *Executor) Run(
	ctx context.Context,
	currentNode string,
	name string,
	input ToolInput,
) (ToolOutput, error) {

	tool, ok := e.registry.Get(name)
	if !ok {
		return nil, fmt.Errorf("tool not found")
	}

	required := tool.RequiredCapability()

	if !e.policy.Can(currentNode, required) {
		return nil, fmt.Errorf(
			"node %s not allowed to use %s",
			currentNode,
			name,
		)
	}

	return tool.Execute(ctx, input)
}
