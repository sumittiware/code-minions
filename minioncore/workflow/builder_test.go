package workflow

import (
	"context"
	"strings"
	"testing"
)

type stubNode struct{ name string }

func (n *stubNode) Name() string                      { return n.name }
func (n *stubNode) Run(context.Context, *State) error { return nil }

func registryWith(names ...string) *Registry {
	reg := NewRegistry()
	for _, name := range names {
		n := name
		reg.Register(n, func() Node { return &stubNode{name: n} })
	}
	return reg
}

func TestBuildEngineValidGraph(t *testing.T) {
	cfg := &WorkflowConfig{
		Start: "a",
		Nodes: []NodeConfig{
			{ID: "a", Next: "b"},
			{ID: "b", OnSuccess: "c", OnFailure: "c"},
			{ID: "c"},
		},
	}

	if _, err := BuildEngine(cfg, registryWith("a", "b", "c")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestBuildEngineRejectsDanglingTransition is the regression guard for a
// transition pointing at a node that is never declared. Previously this surfaced
// only when the engine reached that transition mid-run, after a workspace had been
// created and a repository cloned.
func TestBuildEngineRejectsDanglingTransition(t *testing.T) {
	cfg := &WorkflowConfig{
		Start: "a",
		Nodes: []NodeConfig{
			{ID: "a", OnSuccess: "raise_pr"},
		},
	}

	_, err := BuildEngine(cfg, registryWith("a"))
	if err == nil {
		t.Fatal("expected error for dangling transition target")
	}

	if !strings.Contains(err.Error(), "raise_pr") {
		t.Fatalf("error should name the missing target, got %v", err)
	}
}

func TestBuildEngineRejectsUnregisteredNode(t *testing.T) {
	cfg := &WorkflowConfig{
		Start: "a",
		Nodes: []NodeConfig{{ID: "a", Next: "b"}, {ID: "b"}},
	}

	_, err := BuildEngine(cfg, registryWith("a"))
	if err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("expected not-registered error, got %v", err)
	}
}

func TestBuildEngineRejectsBadConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  *WorkflowConfig
	}{
		{name: "nil config"},
		{name: "no start", cfg: &WorkflowConfig{Nodes: []NodeConfig{{ID: "a"}}}},
		{name: "no nodes", cfg: &WorkflowConfig{Start: "a"}},
		{
			name: "start not declared",
			cfg:  &WorkflowConfig{Start: "z", Nodes: []NodeConfig{{ID: "a"}}},
		},
		{
			name: "duplicate ids",
			cfg: &WorkflowConfig{
				Start: "a",
				Nodes: []NodeConfig{{ID: "a"}, {ID: "a"}},
			},
		},
		{
			name: "empty id",
			cfg: &WorkflowConfig{
				Start: "a",
				Nodes: []NodeConfig{{ID: "a"}, {ID: ""}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := BuildEngine(tc.cfg, registryWith("a")); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
