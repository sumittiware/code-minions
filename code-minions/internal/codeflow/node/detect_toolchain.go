package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/code-minions/internal/toolchain"
	"github.com/sumittiware/minioncore/workflow"
)

// State keys published by detect_toolchain.
//
// Downstream nodes read these rather than re-deriving the language, so the decision is
// made once, is visible in the run log, and the prompt-writing nodes do not each need a
// registry dependency.
const (
	// KeyToolchain is the toolchain name passed to tools.
	KeyToolchain = "toolchain"

	// KeyLanguage is the human-readable language name used in prompts.
	KeyLanguage = "language"

	// KeyTestFileHint describes this language's test naming and layout conventions.
	KeyTestFileHint = "test_file_hint"
)

// DetectToolchainNode identifies which language toolchain drives this repository.
//
// Deterministic: it inspects marker files on disk and consults no model. Everything
// after it — dependency install, pre-check, tests, red-phase classification, and the
// wording of the prompts — depends on this one decision, so it is made explicitly and
// early rather than being guessed repeatedly further down.
type DetectToolchainNode struct {
	Registry *toolchain.Registry
}

func (n *DetectToolchainNode) Name() string {
	return "detect_toolchain"
}

func (n *DetectToolchainNode) Run(
	ctx context.Context,
	state *workflow.State,
) error {
	execCtx, err := execContext(ctx)
	if err != nil {
		return err
	}

	if n.Registry == nil {
		return fmt.Errorf("toolchain registry not configured")
	}

	tc, err := n.Registry.Detect(execCtx.Workspace.RepoPath())
	if err != nil {
		return err
	}

	state.Set(KeyToolchain, tc.Name)
	state.Set(KeyLanguage, tc.Language)
	state.Set(KeyTestFileHint, tc.TestFileHint)

	logf(execCtx, n.Name(),
		"detected %s (image %s, test: %v)", tc.Language, tc.Image, tc.Test,
	)

	return nil
}

// languageOf returns the detected language name for use in prompts.
func languageOf(state *workflow.State) string {
	if lang := state.String(KeyLanguage); lang != "" {
		return lang
	}
	return "unknown-language"
}

// testConventionsOf returns the detected test-layout guidance for use in prompts.
func testConventionsOf(state *workflow.State) string {
	if hint := state.String(KeyTestFileHint); hint != "" {
		return hint
	}
	return "Follow the test naming and layout conventions already used in this repository."
}

// toolchainFor resolves the toolchain recorded by detect_toolchain.
func toolchainFor(
	registry *toolchain.Registry,
	state *workflow.State,
	repoPath string,
) (*toolchain.Toolchain, error) {

	if registry == nil {
		return nil, fmt.Errorf("toolchain registry not configured")
	}

	name, err := state.RequireString(KeyToolchain)
	if err != nil {
		return nil, fmt.Errorf("toolchain not detected: %w", err)
	}

	return registry.Resolve(name, repoPath)
}
