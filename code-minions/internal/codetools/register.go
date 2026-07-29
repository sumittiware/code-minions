package codetools

import (
	"time"

	"github.com/sumittiware/code-minions/internal/github"
	"github.com/sumittiware/code-minions/internal/toolchain"
	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
)

// Deps are the dependencies the tool set needs.
//
// Two runners are supplied deliberately. Isolated executes repository code and
// model-authored changes and must be contained; Host runs commands whose argv this
// service controls and which need network or credentials (clone, push). Wiring is
// explicit so a tool cannot silently gain host access.
type Deps struct {
	// Isolated runs untrusted code (build, test, search).
	Isolated sandbox.Runner

	// Host runs trusted, network-capable git commands.
	Host sandbox.Runner

	// GitHub opens pull requests. It may be nil when no token is configured, in
	// which case create_pr fails with a clear error rather than at startup.
	GitHub *github.Client

	// Toolchains resolves per-language commands and images. Defaults to the
	// supported set when nil.
	Toolchains *toolchain.Registry

	TestTimeout    time.Duration
	BuildTimeout   time.Duration
	InstallTimeout time.Duration

	MaxPatchFiles int
	MaxPatchLines int
}

// RegisterDefaultTools registers every tool the default workflow uses.
//
// Any tool a node calls must appear here: the executor resolves tools by name at
// run time, so an unregistered tool surfaces as a run-time "tool not found"
// rather than a compile error.
func RegisterDefaultTools(reg *tools.Registry, deps Deps) {
	isolated := deps.Isolated
	if isolated == nil {
		isolated = sandbox.NewHostRunner()
	}

	host := deps.Host
	if host == nil {
		host = sandbox.NewHostRunner()
	}

	toolchains := deps.Toolchains
	if toolchains == nil {
		toolchains = toolchain.NewDefaultRegistry(nil)
	}

	// Context gathering.
	reg.Register(&RepoMapTool{})
	reg.Register(&ReadFileTool{})
	reg.Register(&SearchCodeTool{Runner: isolated})

	// Change application.
	reg.Register(&ApplyPatchTool{
		MaxFiles: deps.MaxPatchFiles,
		MaxLines: deps.MaxPatchLines,
	})

	// Dependency resolution: the only step permitted network access.
	reg.Register(&InstallDepsTool{
		Runner:     isolated,
		Toolchains: toolchains,
		Timeout:    deps.InstallTimeout,
	})

	// Verification.
	reg.Register(&BuildCheckTool{
		Runner:     isolated,
		Toolchains: toolchains,
		Timeout:    deps.BuildTimeout,
	})
	reg.Register(&RunTestsTool{
		Runner:     isolated,
		Toolchains: toolchains,
		Timeout:    deps.TestTimeout,
	})

	// Git and delivery.
	reg.Register(&GitCloneTool{Runner: host})
	reg.Register(&GitBranchTool{Runner: host})
	reg.Register(&GitCommitTool{Runner: host})
	reg.Register(&GitPushTool{Runner: host})
	reg.Register(&CreatePRTool{Client: deps.GitHub})
}
