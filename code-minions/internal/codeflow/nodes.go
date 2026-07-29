package codeflow

import (
	"github.com/sumittiware/code-minions/internal/codeflow/node"
	"github.com/sumittiware/code-minions/internal/toolchain"
	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// Deps are the dependencies workflow nodes need at construction time.
type Deps struct {
	// Sandbox creates each task's isolated workspace.
	Sandbox *sandbox.Manager

	// Toolchains resolves the language-specific commands, images, and failure
	// vocabulary for a repository. Defaults to the supported set when nil.
	Toolchains *toolchain.Registry

	// MaxRepairIterations bounds the green-phase code_repair loop.
	MaxRepairIterations int

	// MaxTestIterations bounds the red-phase write_tests loop.
	MaxTestIterations int
}

// RegisterNodes wires every code-minions workflow node into the registry.
//
// Every node id referenced by the workflow config must be registered here.
// BuildEngine resolves ids through this registry, so a missing entry fails the whole
// run at build time with "node not registered".
func RegisterNodes(reg *workflow.Registry, deps Deps) {
	toolchains := deps.Toolchains
	if toolchains == nil {
		toolchains = toolchain.NewDefaultRegistry(nil)
	}

	reg.Register("setup_workspace", func() workflow.Node {
		return &node.SetupWorkspaceNode{Manager: deps.Sandbox}
	})
	reg.Register("clone_repo", func() workflow.Node {
		return &node.CloneRepoNode{}
	})
	reg.Register("detect_toolchain", func() workflow.Node {
		return &node.DetectToolchainNode{Registry: toolchains}
	})
	reg.Register("install_deps", func() workflow.Node {
		return &node.InstallDepsNode{}
	})
	reg.Register("build_context_for_change", func() workflow.Node {
		return &node.BuildContextForChangeNode{Toolchains: toolchains}
	})
	reg.Register("planner", func() workflow.Node {
		return &node.PlannerNode{}
	})
	reg.Register("write_tests", func() workflow.Node {
		return &node.WriteTestsNode{MaxAttempts: deps.MaxTestIterations}
	})
	reg.Register("verify_red", func() workflow.Node {
		return &node.VerifyRedNode{Toolchains: toolchains}
	})
	reg.Register("engineer", func() workflow.Node {
		return &node.EngineerNode{}
	})
	reg.Register("build_check", func() workflow.Node {
		return &node.BuildCheckNode{}
	})
	reg.Register("run_tests", func() workflow.Node {
		return &node.RunTestsNode{}
	})
	reg.Register("code_repair", func() workflow.Node {
		return &node.CodeRepairNode{
			MaxIterations: deps.MaxRepairIterations,
			Toolchains:    toolchains,
		}
	})
	reg.Register("write_pr_description", func() workflow.Node {
		return &node.WritePRDescriptionNode{}
	})
	reg.Register("raise_pr", func() workflow.Node {
		return &node.RaisePRNode{}
	})
}

// NodePolicy grants each node exactly the tool capabilities it uses.
//
// Grants are keyed by node name because Executor.Run checks
// policy.Can(state.CurrentNode, ...). A grant under any other key silently denies
// the tool at run time, so this must track which node actually makes each call.
func NodePolicy() *tools.Policy {
	policy := tools.NewPolicy()

	grants := map[string][]tools.Capability{
		"clone_repo": {tools.CapRepoClone, tools.CapGitWrite},

		// install_deps is the only node granted the network-capable install
		// capability; keeping it isolated is why that capability is separate.
		"install_deps": {tools.CapInstallDeps},

		"build_context_for_change": {
			tools.CapRepoMap, tools.CapReadFile,
		},
		"planner": {tools.CapReadFile},

		// Red phase: writes test files, then verifies they fail.
		"write_tests": {tools.CapReadFile, tools.CapWriteFile},
		"verify_red":  {tools.CapRunTests},

		// Green phase.
		"engineer":    {tools.CapReadFile, tools.CapWriteFile},
		"build_check": {tools.CapBuild},
		"run_tests":   {tools.CapRunTests},
		"code_repair": {
			tools.CapRepoMap, tools.CapReadFile, tools.CapWriteFile,
		},

		"raise_pr": {
			tools.CapGitWrite, tools.CapGitDiff, tools.CapCreatePR,
		},
	}

	for nodeName, caps := range grants {
		for _, cap := range caps {
			policy.Allow(nodeName, cap)
		}
	}

	return policy
}

// RetrySkipNodes lists nodes that must never be retried by the transient retry
// middleware.
//
// Their failure is a verification result, not a blip: re-running them against an
// unchanged tree burns time to reach the same answer. The engine routes their failure
// to a repair node instead. verify_red is included for the same reason in reverse —
// its "failure" means the test did not fail, which re-running cannot change.
func RetrySkipNodes() []string {
	return []string{"verify_red", "build_check", "run_tests", "code_repair", "write_tests"}
}
