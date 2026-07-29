// Package toolchain describes how to install, verify, and test a repository in a
// given language, and how to interpret that language's failure output.
//
// It exists so the pipeline's language-specific behavior lives in one place rather
// than being hardcoded across the tools, nodes, and prompts. Definitions are data
// rather than interface implementations: adding a language should be a table entry,
// and every field should be directly testable without running a container.
package toolchain

import (
	"regexp"
	"strings"

	"github.com/sumittiware/code-minions/internal/patchutil"
)

// Toolchain is a language's commands and failure vocabulary, already resolved against
// a specific repository.
//
// Resolution matters: several fields depend on what the repository actually contains
// (a Python project with requirements.txt installs differently from one with only
// pyproject.toml), so a Toolchain is produced by Registry.Detect rather than being a
// package-level constant.
type Toolchain struct {
	// Name is the stable key passed through workflow state and tool input.
	Name string

	// Language is the human name used in prompts ("Go", "Python").
	Language string

	// Image is the container image these commands run in.
	Image string

	// Install fetches dependencies. It is the only step permitted network access,
	// and is nil for languages whose test command resolves dependencies itself.
	Install []string

	// PreCheck is a fast correctness gate run before the test suite — a compile or
	// syntax check. Nil means the language has no such step and the node is skipped.
	PreCheck []string

	// Test runs the repository's tests.
	Test []string

	// Env holds extra KEY=VALUE entries every command in this toolchain needs.
	Env []string

	// TestFileHint tells the test-authoring prompt where tests belong and how they
	// are named in this language.
	TestFileHint string

	// fileRef extracts source file paths from failure output.
	fileRef *regexp.Regexp

	// invalidRed and validRed classify a pre-implementation failure. See ClassifyRed.
	invalidRed []signal
	validRed   []signal
}

// HasInstall reports whether this toolchain needs a dependency install step.
func (t *Toolchain) HasInstall() bool { return len(t.Install) > 0 }

// HasPreCheck reports whether this toolchain has a fast pre-test check.
func (t *Toolchain) HasPreCheck() bool { return len(t.PreCheck) > 0 }

// FileRefs returns source file paths named in build or test output, in order of first
// appearance and without duplicates.
//
// These are the highest-signal candidates for inclusion in a repair prompt: the
// toolchain itself has already pointed at them.
func (t *Toolchain) FileRefs(output string) []string {
	if t.fileRef == nil || output == "" {
		return nil
	}

	var (
		refs []string
		seen = map[string]bool{}
	)

	for _, m := range t.fileRef.FindAllStringSubmatch(output, -1) {
		if len(m) < 2 {
			continue
		}

		path := strings.TrimPrefix(strings.TrimSpace(m[1]), "./")
		if path == "" || seen[path] {
			continue
		}

		seen[path] = true
		refs = append(refs, path)
	}

	return refs
}

// IsTestFile reports whether a repository-relative path is a test file.
//
// This delegates to patchutil, which already recognizes the conventions of every
// language defined here; duplicating the rules per toolchain would let the two drift
// and the tamper detection in the green phase depends on them agreeing.
func (t *Toolchain) IsTestFile(path string) bool {
	return patchutil.IsTestFile(path)
}
