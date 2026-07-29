package workflow

import "context"

type Node interface {
	Name() string
	Run(ctx context.Context, state *State) error
}
