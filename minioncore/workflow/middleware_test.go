package workflow

import (
	"context"
	"errors"
	"testing"
)

type countingNode struct {
	name  string
	calls *int
	err   error
}

func (n *countingNode) Name() string { return n.name }

func (n *countingNode) Run(context.Context, *State) error {
	*n.calls++
	return n.err
}

// TestRetryMiddlewareRetriesTransientFailures covers the intended use: a node that
// fails for an incidental reason is re-run.
func TestRetryMiddlewareRetriesTransientFailures(t *testing.T) {
	calls := 0
	node := &countingNode{name: "flaky", calls: &calls, err: errors.New("boom")}

	runner := RetryMiddleware(3)(func(
		ctx context.Context, state *State, n Node,
	) error {
		return n.Run(ctx, state)
	})

	if err := runner(context.Background(), NewState("t", 0), node); err == nil {
		t.Fatal("expected error")
	}

	if calls != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls)
	}
}

// TestRetryMiddlewareSkipsListedNodes is the regression guard for re-running a test
// suite against an unchanged tree: a failing verification node must be attempted
// once and then routed to its OnFailure transition, not retried.
func TestRetryMiddlewareSkipsListedNodes(t *testing.T) {
	calls := 0
	node := &countingNode{
		name: "run_tests", calls: &calls, err: errors.New("tests failed"),
	}

	runner := RetryMiddleware(3, "run_tests")(func(
		ctx context.Context, state *State, n Node,
	) error {
		return n.Run(ctx, state)
	})

	if err := runner(context.Background(), NewState("t", 0), node); err == nil {
		t.Fatal("expected error")
	}

	if calls != 1 {
		t.Fatalf("expected exactly 1 attempt for a skipped node, got %d", calls)
	}
}

func TestRetryMiddlewareStopsOnSuccess(t *testing.T) {
	calls := 0
	node := &countingNode{name: "ok", calls: &calls}

	runner := RetryMiddleware(3)(func(
		ctx context.Context, state *State, n Node,
	) error {
		return n.Run(ctx, state)
	})

	if err := runner(context.Background(), NewState("t", 0), node); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if calls != 1 {
		t.Fatalf("expected 1 attempt, got %d", calls)
	}
}

// TestRetryMiddlewareHonoursCancellation ensures a cancelled run does not keep
// retrying.
func TestRetryMiddlewareHonoursCancellation(t *testing.T) {
	calls := 0
	node := &countingNode{name: "x", calls: &calls, err: errors.New("boom")}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	runner := RetryMiddleware(5)(func(
		c context.Context, state *State, n Node,
	) error {
		return n.Run(c, state)
	})

	if err := runner(ctx, NewState("t", 0), node); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	if calls != 0 {
		t.Fatalf("expected no attempts after cancellation, got %d", calls)
	}
}
