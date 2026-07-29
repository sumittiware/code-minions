package codeflow

import (
	"context"

	"github.com/sumittiware/minioncore/tools"
)

// capabilityProbe stands in for a real tool in policy tests.
//
// The policy test only needs each tool's name and required capability, so probes
// avoid pulling docker, git, and the GitHub API into a unit test. The capabilities
// below must mirror the real tools in internal/codetools.
type capabilityProbe struct {
	name string
	cap  tools.Capability
}

func (p *capabilityProbe) Name() string                         { return p.name }
func (p *capabilityProbe) RequiredCapability() tools.Capability { return p.cap }

func (p *capabilityProbe) Execute(
	context.Context, tools.ToolInput,
) (tools.ToolOutput, error) {
	return tools.ToolOutput{}, nil
}

func registerCapabilityProbes(reg *tools.Registry) {
	probes := []*capabilityProbe{
		{"repo_map", tools.CapRepoMap},
		{"read_file", tools.CapReadFile},
		{"search_code", tools.CapReadFile},
		{"apply_patch", tools.CapWriteFile},
		{"build_check", tools.CapBuild},
		{"run_tests", tools.CapRunTests},
		{"install_deps", tools.CapInstallDeps},
		{"git_clone", tools.CapRepoClone},
		{"git_checkout_branch", tools.CapGitWrite},
		{"git_commit", tools.CapGitWrite},
		{"git_push", tools.CapGitWrite},
		{"create_pr", tools.CapCreatePR},
	}

	for _, p := range probes {
		reg.Register(p)
	}
}

func testContext() context.Context { return context.Background() }
