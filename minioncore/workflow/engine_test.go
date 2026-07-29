package workflow

import (
	"context"
	"testing"
)

type testNode struct {
	name   string
	called *bool
}

func (n *testNode) Name() string { return n.name }

func (n *testNode) Run(ctx context.Context, state *State) error {
	*n.called = true
	return nil
}

// TestEngineRun_Transitions verifies that the engine walks through nodes using
// the configured transitions and marks the state as COMPLETED.
func TestEngineRun_Transitions(t *testing.T) {
	start := "start"
	engine := NewEngine(start)

	startCalled := false
	endCalled := false

	engine.Register(&testNode{name: "start", called: &startCalled}, Transition{
		Next: "end",
	})
	engine.Register(&testNode{name: "end", called: &endCalled}, Transition{})

	state := &State{
		TaskID: "test-task",
		Status: "PENDING",
	}

	if err := engine.Run(context.Background(), state); err != nil {
		t.Fatalf("engine.Run returned error: %v", err)
	}

	if !startCalled || !endCalled {
		t.Fatalf("expected both start and end nodes to be called")
	}

	if state.Status != "COMPLETED" {
		t.Fatalf("expected status COMPLETED, got %s", state.Status)
	}
}
