package workflow

import "fmt"

// BuildEngine constructs an Engine from a workflow config and a node registry.
//
// The graph is validated up front: every declared node must be registered, every
// transition target must be a declared node, and the start node must exist. These
// are configuration errors, and catching them here turns a mid-run "node not
// found" — after a workspace has been created and a repository cloned — into a
// failure before any work begins.
func BuildEngine(cfg *WorkflowConfig, reg *Registry) (*Engine, error) {
	if cfg == nil {
		return nil, fmt.Errorf("workflow config is nil")
	}

	if cfg.Start == "" {
		return nil, fmt.Errorf("workflow config has no start node")
	}

	if len(cfg.Nodes) == 0 {
		return nil, fmt.Errorf("workflow config declares no nodes")
	}

	declared := make(map[string]bool, len(cfg.Nodes))
	for _, n := range cfg.Nodes {
		if n.ID == "" {
			return nil, fmt.Errorf("workflow config has a node with an empty id")
		}
		if declared[n.ID] {
			return nil, fmt.Errorf("duplicate node id: %s", n.ID)
		}
		declared[n.ID] = true
	}

	if !declared[cfg.Start] {
		return nil, fmt.Errorf("start node not declared: %s", cfg.Start)
	}

	engine := NewEngine(cfg.Start)

	for _, n := range cfg.Nodes {
		targets := map[string]string{
			"next":       n.Next,
			"on_success": n.OnSuccess,
			"on_failure": n.OnFailure,
		}

		for label, target := range targets {
			if target != "" && !declared[target] {
				return nil, fmt.Errorf(
					"node %s: %s target not declared: %s", n.ID, label, target,
				)
			}
		}

		node, ok := reg.Create(n.ID)
		if !ok {
			return nil, fmt.Errorf("node not registered: %s", n.ID)
		}

		engine.Register(node, Transition{
			Next:      n.Next,
			OnSuccess: n.OnSuccess,
			OnFailure: n.OnFailure,
		})
	}

	return engine, nil
}
