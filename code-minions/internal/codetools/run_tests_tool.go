package codetools

import (
	"context"
	"fmt"
	"time"

	"github.com/sumittiware/code-minions/internal/toolchain"
	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
)

const (
	defaultTestTimeout    = 5 * time.Minute
	defaultBuildTimeout   = 2 * time.Minute
	defaultInstallTimeout = 10 * time.Minute

	// Command output is fed to the model; keep enough tail to diagnose a failure
	// without flooding the prompt.
	maxTestOutputLines    = 250
	maxBuildOutputLines   = 150
	maxInstallOutputLines = 60
)

// resolveToolchain reads the toolchain name from tool input and resolves it against the
// workspace.
//
// The name originates from the detect_toolchain node and is looked up in the registry,
// never taken as a command. That is deliberate: it keeps these tools semantic
// ("run this repository's tests") rather than turning them into an arbitrary command
// runner that model output could steer.
func resolveToolchain(
	registry *toolchain.Registry,
	input tools.ToolInput,
	workspace string,
) (*toolchain.Toolchain, error) {

	if registry == nil {
		return nil, fmt.Errorf("toolchain registry not configured")
	}

	name, err := stringInput(input, "toolchain")
	if err != nil {
		return nil, err
	}

	return registry.Resolve(name, workspace)
}

// RunTestsTool runs the repository's test suite using its detected toolchain.
//
// It executes repository code and model-authored changes, so it always goes through the
// isolated Runner (a container in any non-development setup) with no network.
type RunTestsTool struct {
	Runner     sandbox.Runner
	Toolchains *toolchain.Registry
	Timeout    time.Duration
}

func (t *RunTestsTool) Name() string {
	return "run_tests"
}

func (t *RunTestsTool) RequiredCapability() tools.Capability {
	return tools.CapRunTests
}

func (t *RunTestsTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	workspace, err := stringInput(input, "workspace")
	if err != nil {
		return nil, err
	}

	tc, err := resolveToolchain(t.Toolchains, input, workspace)
	if err != nil {
		return nil, err
	}

	timeout := t.Timeout
	if timeout <= 0 {
		timeout = defaultTestTimeout
	}

	res, err := t.Runner.Exec(ctx, sandbox.ExecRequest{
		Workspace: workspace,
		Argv:      tc.Test,
		Env:       tc.Env,
		Image:     tc.Image,
		Network:   false,
		Timeout:   timeout,
	})
	if err != nil {
		// The suite could not be run at all; that is an infrastructure failure, not
		// a test result.
		return nil, err
	}

	return tools.ToolOutput{
		"success":   res.Success(),
		"output":    truncateTail(res.Output, maxTestOutputLines),
		"exit_code": res.ExitCode,
		"timed_out": res.TimedOut,
		"toolchain": tc.Name,
	}, nil
}

// BuildCheckTool runs the toolchain's fast pre-test check.
//
// This is the cheap first rung of the feedback ladder: a patch that does not compile or
// parse is rejected in seconds instead of consuming a full test cycle. Languages with
// no such step report success with skipped=true rather than failing.
type BuildCheckTool struct {
	Runner     sandbox.Runner
	Toolchains *toolchain.Registry
	Timeout    time.Duration
}

func (t *BuildCheckTool) Name() string {
	return "build_check"
}

func (t *BuildCheckTool) RequiredCapability() tools.Capability {
	return tools.CapBuild
}

func (t *BuildCheckTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	workspace, err := stringInput(input, "workspace")
	if err != nil {
		return nil, err
	}

	tc, err := resolveToolchain(t.Toolchains, input, workspace)
	if err != nil {
		return nil, err
	}

	if !tc.HasPreCheck() {
		return tools.ToolOutput{
			"success":   true,
			"skipped":   true,
			"output":    fmt.Sprintf("%s has no pre-test check step", tc.Language),
			"toolchain": tc.Name,
		}, nil
	}

	timeout := t.Timeout
	if timeout <= 0 {
		timeout = defaultBuildTimeout
	}

	res, err := t.Runner.Exec(ctx, sandbox.ExecRequest{
		Workspace: workspace,
		Argv:      tc.PreCheck,
		Env:       tc.Env,
		Image:     tc.Image,
		Network:   false,
		Timeout:   timeout,
	})
	if err != nil {
		return nil, err
	}

	return tools.ToolOutput{
		"success":   res.Success(),
		"skipped":   false,
		"output":    truncateTail(res.Output, maxBuildOutputLines),
		"exit_code": res.ExitCode,
		"timed_out": res.TimedOut,
		"toolchain": tc.Name,
	}, nil
}

// InstallDepsTool fetches the repository's dependencies.
//
// This is the only tool that executes repository-influenced commands with network
// access, because dependency resolution inherently requires it. It is deliberately
// separate from build and test so those stay offline: arbitrary test code never gets a
// network path, which is the property worth protecting.
type InstallDepsTool struct {
	Runner     sandbox.Runner
	Toolchains *toolchain.Registry
	Timeout    time.Duration
}

func (t *InstallDepsTool) Name() string {
	return "install_deps"
}

func (t *InstallDepsTool) RequiredCapability() tools.Capability {
	return tools.CapInstallDeps
}

func (t *InstallDepsTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	workspace, err := stringInput(input, "workspace")
	if err != nil {
		return nil, err
	}

	tc, err := resolveToolchain(t.Toolchains, input, workspace)
	if err != nil {
		return nil, err
	}

	if !tc.HasInstall() {
		return tools.ToolOutput{
			"success":   true,
			"skipped":   true,
			"output":    fmt.Sprintf("%s resolves dependencies during build", tc.Language),
			"toolchain": tc.Name,
		}, nil
	}

	timeout := t.Timeout
	if timeout <= 0 {
		timeout = defaultInstallTimeout
	}

	res, err := t.Runner.Exec(ctx, sandbox.ExecRequest{
		Workspace: workspace,
		Argv:      tc.Install,
		Env:       tc.Env,
		Image:     tc.Image,
		Network:   true,
		Timeout:   timeout,
	})
	if err != nil {
		return nil, err
	}

	if !res.Success() {
		return nil, &toolError{
			tool:   t.Name(),
			code:   res.ExitCode,
			output: truncateTail(res.Output, maxInstallOutputLines),
		}
	}

	return tools.ToolOutput{
		"success":   true,
		"skipped":   false,
		"output":    truncateTail(res.Output, maxInstallOutputLines),
		"toolchain": tc.Name,
	}, nil
}
