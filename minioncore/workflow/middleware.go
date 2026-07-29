package workflow

import (
	"context"
	"log"
)

type NodeRunner func(
	ctx context.Context,
	state *State,
	node Node,
) error

type Middleware func(next NodeRunner) NodeRunner

func LoggingMiddleware() Middleware {
	return func(next NodeRunner) NodeRunner {
		return func(
			ctx context.Context,
			state *State,
			node Node,
		) error {
			log.Println("START:", node.Name())

			err := next(ctx, state, node)

			log.Println("END:", node.Name(), "err:", err)

			return err
		}
	}
}

// RetryMiddleware retries a node up to max times on error, to absorb transient
// failures (a flaky exec, a network blip).
//
// Nodes listed in skip are never retried. Use this for nodes whose failure is
// semantically meaningful rather than transient: a failing test suite should be
// routed to its OnFailure transition so a repair node can change the code, not
// re-run unchanged against the same tree.
func RetryMiddleware(max int, skip ...string) Middleware {
	skipSet := make(map[string]bool, len(skip))
	for _, name := range skip {
		skipSet[name] = true
	}

	return func(next NodeRunner) NodeRunner {
		return func(
			ctx context.Context,
			state *State,
			node Node,
		) error {
			attempts := max
			if attempts < 1 || skipSet[node.Name()] {
				attempts = 1
			}

			var err error

			for i := 0; i < attempts; i++ {
				if ctx.Err() != nil {
					return ctx.Err()
				}

				err = next(ctx, state, node)
				if err == nil {
					return nil
				}
			}

			return err
		}
	}
}
