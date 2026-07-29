package codeflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// workflowConfigPath locates the real graph definition relative to this package.
const workflowConfigPath = "../../configs/code-minion.json"

// TestDefaultWorkflowBuilds is the regression guard for an unrunnable pipeline:
// the shipped graph must reference only registered nodes and declared transition
// targets. Both classes of mistake previously failed only at run time, after a
// workspace had been created and a repository cloned.
func TestDefaultWorkflowBuilds(t *testing.T) {
	cfg := loadWorkflow(t)

	reg := workflow.NewRegistry()
	RegisterNodes(reg, Deps{
		Sandbox:             sandbox.NewManager(t.TempDir()),
		MaxRepairIterations: 2,
		MaxTestIterations:   2,
	})

	if _, err := workflow.BuildEngine(cfg, reg); err != nil {
		t.Fatalf("default workflow does not build: %v", err)
	}
}

// TestWorkflowDetectsToolchainBeforeInstalling pins the ordering multi-language
// support depends on: the language must be known before dependencies are installed,
// and both must happen before any repository content is read for context.
func TestWorkflowDetectsToolchainBeforeInstalling(t *testing.T) {
	cfg := loadWorkflow(t)

	byID := make(map[string]workflow.NodeConfig, len(cfg.Nodes))
	for _, n := range cfg.Nodes {
		byID[n.ID] = n
	}

	for _, required := range []string{"detect_toolchain", "install_deps"} {
		if _, ok := byID[required]; !ok {
			t.Fatalf("multi-language pipeline must declare a %q node", required)
		}
	}

	if got := byID["clone_repo"].Next; got != "detect_toolchain" {
		t.Errorf("clone_repo should hand off to detect_toolchain, got %q", got)
	}

	if got := byID["detect_toolchain"].Next; got != "install_deps" {
		t.Errorf("detect_toolchain should hand off to install_deps, got %q", got)
	}
}

// TestWorkflowIsTestDriven pins the shape that makes this pipeline test-driven:
// tests are authored and confirmed failing before the implementation node runs.
func TestWorkflowIsTestDriven(t *testing.T) {
	cfg := loadWorkflow(t)

	byID := make(map[string]workflow.NodeConfig, len(cfg.Nodes))
	for _, n := range cfg.Nodes {
		byID[n.ID] = n
	}

	for _, required := range []string{"write_tests", "verify_red"} {
		if _, ok := byID[required]; !ok {
			t.Fatalf("test-driven pipeline must declare a %q node", required)
		}
	}

	// The red phase must precede implementation.
	if got := byID["planner"].Next; got != "write_tests" {
		t.Errorf("planner should hand off to write_tests, got %q", got)
	}

	if got := byID["write_tests"].Next; got != "verify_red" {
		t.Errorf("write_tests should hand off to verify_red, got %q", got)
	}

	// Only a confirmed-failing test may unlock the implementation phase.
	if got := byID["verify_red"].OnSuccess; got != "engineer" {
		t.Errorf("verify_red success should reach engineer, got %q", got)
	}

	// A test that did not fail must loop back to be strengthened, not proceed.
	if got := byID["verify_red"].OnFailure; got != "write_tests" {
		t.Errorf("verify_red failure should loop back to write_tests, got %q", got)
	}

	// Nothing may reach the implementation phase except through verify_red.
	for _, n := range cfg.Nodes {
		if n.ID == "verify_red" {
			continue
		}

		for label, target := range map[string]string{
			"next": n.Next, "on_success": n.OnSuccess, "on_failure": n.OnFailure,
		} {
			if target == "engineer" {
				t.Errorf(
					"node %s %s reaches engineer without passing verify_red",
					n.ID, label,
				)
			}
		}
	}
}

// TestEveryDeclaredNodeIsRegistered fails with the specific missing id, which is
// more actionable than the generic build error.
func TestEveryDeclaredNodeIsRegistered(t *testing.T) {
	cfg := loadWorkflow(t)

	reg := workflow.NewRegistry()
	RegisterNodes(reg, Deps{
		Sandbox:             sandbox.NewManager(t.TempDir()),
		MaxRepairIterations: 2,
		MaxTestIterations:   2,
	})

	for _, n := range cfg.Nodes {
		if _, ok := reg.Create(n.ID); !ok {
			t.Errorf("node declared in workflow but not registered: %s", n.ID)
		}
	}
}

// nodeToolCalls records which tools each node actually invokes.
//
// Keeping this explicit is what makes the policy testable: the executor checks
// capabilities against the *node name*, so a grant recorded under any other name
// silently denies the call at run time.
var nodeToolCalls = map[string][]string{
	"clone_repo":               {"git_clone", "git_checkout_branch"},
	"install_deps":             {"install_deps"},
	"build_context_for_change": {"repo_map", "read_file", "search_code"},

	// Red phase.
	"write_tests": {"apply_patch"},
	"verify_red":  {"run_tests"},

	// Green phase.
	"engineer":    {"apply_patch"},
	"build_check": {"build_check"},
	"run_tests":   {"run_tests"},
	"code_repair": {"repo_map", "read_file", "search_code", "apply_patch"},

	"raise_pr": {"git_commit", "git_push", "create_pr"},
}

// TestPolicyPermitsEveryNodeToolCall asserts each node may call the tools it uses.
func TestPolicyPermitsEveryNodeToolCall(t *testing.T) {
	registry := tools.NewRegistry()
	registerCapabilityProbes(registry)

	policy := NodePolicy()
	executor := tools.NewExecutor(registry, policy)

	for node, toolNames := range nodeToolCalls {
		for _, name := range toolNames {
			tool, ok := registry.Get(name)
			if !ok {
				t.Fatalf("probe missing for tool %q", name)
			}

			if !policy.Can(node, tool.RequiredCapability()) {
				t.Errorf(
					"node %q calls tool %q but lacks capability %q",
					node, name, tool.RequiredCapability(),
				)
			}
		}
	}

	// A capability the policy does not grant must still be denied, so the test
	// above is not passing because everything is permitted.
	if _, err := executor.Run(
		testContext(), "planner", "create_pr", tools.ToolInput{},
	); err == nil {
		t.Error("expected planner to be denied create_pr")
	}
}

// TestRetrySkipCoversVerificationNodes ensures nodes whose failure is a result,
// not a blip, are never retried against an unchanged tree.
func TestRetrySkipCoversVerificationNodes(t *testing.T) {
	skip := map[string]bool{}
	for _, n := range RetrySkipNodes() {
		skip[n] = true
	}

	for _, required := range []string{"build_check", "run_tests", "verify_red"} {
		if !skip[required] {
			t.Errorf("node %q must be excluded from transient retry", required)
		}
	}
}

func loadWorkflow(t *testing.T) *workflow.WorkflowConfig {
	t.Helper()

	path, err := filepath.Abs(workflowConfigPath)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("workflow config not found at %s: %v", path, err)
	}

	cfg, err := workflow.LoadWorkflow(path)
	if err != nil {
		t.Fatalf("load workflow: %v", err)
	}

	return cfg
}
