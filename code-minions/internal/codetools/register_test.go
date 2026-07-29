package codetools

import (
	"testing"

	"github.com/sumittiware/minioncore/tools"
)

// TestRegisterDefaultToolsRegistersEveryTool pins the registered tool set.
//
// The executor resolves tools by name at run time, so a tool a node calls but
// nobody registered is a run-time "tool not found" rather than a compile error.
// This is the guard for that class of mistake.
func TestRegisterDefaultToolsRegistersEveryTool(t *testing.T) {
	// This table is mirrored by the capability probes in the codeflow policy test.
	// If a capability changes here, update that table too.
	expected := map[string]tools.Capability{
		"repo_map":            tools.CapRepoMap,
		"read_file":           tools.CapReadFile,
		"search_code":         tools.CapReadFile,
		"apply_patch":         tools.CapWriteFile,
		"build_check":         tools.CapBuild,
		"run_tests":           tools.CapRunTests,
		"git_clone":           tools.CapRepoClone,
		"git_checkout_branch": tools.CapGitWrite,
		"git_commit":          tools.CapGitWrite,
		"git_push":            tools.CapGitWrite,
		"create_pr":           tools.CapCreatePR,
	}

	reg := tools.NewRegistry()
	RegisterDefaultTools(reg, Deps{})

	for name, wantCap := range expected {
		tool, ok := reg.Get(name)
		if !ok {
			t.Errorf("tool %q not registered", name)
			continue
		}

		if got := tool.RequiredCapability(); got != wantCap {
			t.Errorf("tool %q: capability = %q, want %q", name, got, wantCap)
		}

		if tool.Name() != name {
			t.Errorf("tool registered as %q reports name %q", name, tool.Name())
		}
	}
}

// TestRegisterDefaultToolsHandlesNilRunners verifies the registration path does not
// depend on runners being supplied, so tests can construct the set cheaply.
func TestRegisterDefaultToolsHandlesNilRunners(t *testing.T) {
	reg := tools.NewRegistry()
	RegisterDefaultTools(reg, Deps{})

	tool, ok := reg.Get("run_tests")
	if !ok {
		t.Fatal("run_tests not registered")
	}

	rt, ok := tool.(*RunTestsTool)
	if !ok {
		t.Fatalf("unexpected type %T", tool)
	}

	if rt.Runner == nil {
		t.Fatal("expected a fallback runner rather than nil")
	}
}
