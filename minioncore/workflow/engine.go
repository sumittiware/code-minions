package workflow

import (
	"context"
	"fmt"
)

type Engine struct {
	nodes       map[string]Node
	transitions map[string]Transition
	start       string
	middlewares []Middleware
}

func NewEngine(start string) *Engine {
	return &Engine{
		nodes:       make(map[string]Node),
		transitions: make(map[string]Transition),
		start:       start,
	}
}

func (e *Engine) Use(m Middleware) {
	e.middlewares = append(e.middlewares, m)
}

func (e *Engine) Register(node Node, t Transition) {
	e.nodes[node.Name()] = node
	e.transitions[node.Name()] = t
}

func (e *Engine) Run(ctx context.Context, state *State) error {

	current := e.start
	runner := e.buildRunner()

	for current != "" {

		node, ok := e.nodes[current]
		if !ok {
			state.Status = "FAILED"
			return fmt.Errorf("node not found: %s", current)
		}

		state.CurrentNode = current

		err := runner(ctx, state, node)

		t := e.transitions[current]

		if err != nil {
			if t.OnFailure != "" {
				current = t.OnFailure
				continue
			}
			state.Status = "FAILED"
			return fmt.Errorf("node failed: %s: %w", current, err)
		}

		if t.Next != "" {
			current = t.Next
			continue
		}

		if t.OnSuccess != "" {
			current = t.OnSuccess
			continue
		}

		current = ""
	}

	state.Status = "COMPLETED"
	return nil
}

func (e *Engine) buildRunner() NodeRunner {

	runner := func(
		ctx context.Context,
		state *State,
		node Node,
	) error {
		return node.Run(ctx, state)
	}

	for i := len(e.middlewares) - 1; i >= 0; i-- {
		runner = e.middlewares[i](runner)
	}

	return runner
}
