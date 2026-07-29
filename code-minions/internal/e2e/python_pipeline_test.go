package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sumittiware/code-minions/internal/codeflow/node"
)

// The scenario mirrors the Go one: subtract is missing from widget.py. A test-driven
// run must author a failing test for it, confirm it fails, then implement it.
//
// The test imports the missing name (`from widget import subtract`) rather than
// calling an undefined bare name, because that is both the idiomatic way Python code
// actually references another module's function and the case verified by hand: it
// raises ImportError, one of the signals toolchain.pythonValidRed recognizes.
const (
	pyTestPatch = "--- /dev/null\n" +
		"+++ b/test_subtract.py\n" +
		"@@ -0,0 +1,8 @@\n" +
		"+import unittest\n" +
		"+from widget import subtract\n" +
		"+\n" +
		"+class TestSubtract(unittest.TestCase):\n" +
		"+    def test_subtract(self):\n" +
		"+        self.assertEqual(subtract(5, 3), 2)\n" +
		"+\n" +
		"+\n" +
		"+if __name__ == \"__main__\":\n" +
		"+    unittest.main()\n"

	pyImplPatch = "--- a/widget.py\n" +
		"+++ b/widget.py\n" +
		"@@ -1,2 +1,5 @@\n" +
		" def add(a, b):\n" +
		"     return a + b\n" +
		"+\n" +
		"+def subtract(a, b):\n" +
		"+    return a - b\n"
)

// pythonTDDLLM plays each phase of a test-driven run against the Python fixture.
type pythonTDDLLM struct {
	testPatch string
	implPatch string
	phases    []string
}

func (l *pythonTDDLLM) Complete(_ context.Context, prompt string) (string, error) {
	switch {
	case strings.Contains(prompt, "planning agent"):
		l.phases = append(l.phases, "plan")
		return `{"behavior":"subtract returns the difference",` +
			`"test_cases":[{"name":"test_subtract","file":"test_subtract.py",` +
			`"asserts":"subtract(5,3) == 2"}],` +
			`"implementation":"add subtract","existing_coverage":""}`, nil

	case strings.Contains(prompt, "before any implementation exists"):
		l.phases = append(l.phases, "red")
		// Fenced on purpose: models do this, and the pipeline must tolerate it.
		return "```diff\n" + l.testPatch + "```", nil

	case strings.Contains(prompt, "Summarize this change"):
		l.phases = append(l.phases, "summary")
		return "Add subtract to widget\n\nsubtract was missing; a failing test was " +
			"written first, then the implementation.", nil

	default:
		l.phases = append(l.phases, "green")
		return l.implPatch, nil
	}
}

// TestPythonTDDHappyPath is the real proof of the toolchain abstraction: the same
// graph, tools, and node code that drives Go drives a Python repository correctly —
// detecting the language, skipping the install step (no third-party dependency
// declared), running the compileall pre-check, classifying an ImportError as valid
// red, and reaching green with stdlib unittest. No Docker or network is needed: this
// runs through HostRunner, exactly like the Go e2e tests.
func TestPythonTDDHappyPath(t *testing.T) {
	requirePython(t)

	repo := newPythonFixtureRepo(t)
	llm := &pythonTDDLLM{testPatch: pyTestPatch, implPatch: pyImplPatch}

	state, execCtx, runErr := runPipeline(t, repo, llm)
	if runErr != nil {
		t.Fatalf("pipeline failed: %v", runErr)
	}

	if got := state.String(node.KeyToolchain); got != "python" {
		t.Fatalf("toolchain = %q, want python", got)
	}

	if got := strings.Join(llm.phases, ","); !strings.HasPrefix(got, "plan,red,green") {
		t.Fatalf("phases ran in the wrong order: %s", got)
	}

	if !state.Bool("red_verified") {
		t.Error("expected the red phase to have been confirmed")
	}

	if !state.Bool("tests_passed") {
		t.Error("expected tests to pass at the end (green)")
	}

	if got := state.String("pr_url"); got != "https://example.test/pr/1" {
		t.Fatalf("pr_url = %q, want the created pull request URL", got)
	}

	if got := state.Strings(node.KeyTestFilesWritten); len(got) != 1 ||
		got[0] != "test_subtract.py" {
		t.Fatalf("test_files_written = %v, want [test_subtract.py]", got)
	}

	if got := state.Strings(node.KeyImplTouchedTests); len(got) != 0 {
		t.Errorf("implementation phase should not have modified tests, got %v", got)
	}

	repoPath := execCtx.Workspace.RepoPath()
	assertFileContains(t, filepath.Join(repoPath, "test_subtract.py"), "test_subtract")
	assertFileContains(t, filepath.Join(repoPath, "widget.py"), "def subtract")

	assertLogsReadable(t, execCtx.Workspace.Path)
}

// TestPythonBuildCheckCatchesSyntaxError proves the pre-check step actually works for
// a language with no compiler: a syntactically broken patch must be rejected in the
// build_check node rather than reaching the test runner.
func TestPythonBuildCheckCatchesSyntaxError(t *testing.T) {
	requirePython(t)

	repo := newPythonFixtureRepo(t)

	// The authored test is fine, but the implementation is not valid Python.
	llm := &pythonTDDLLM{
		testPatch: pyTestPatch,
		implPatch: "--- a/widget.py\n" +
			"+++ b/widget.py\n" +
			"@@ -1,2 +1,4 @@\n" +
			" def add(a, b):\n" +
			"     return a + b\n" +
			"+\n" +
			"+def subtract(a, b)\n" +
			"+    return a - b\n",
	}

	state, _, runErr := runPipeline(t, repo, llm)
	if runErr == nil {
		t.Fatal("expected the run to fail after exhausting repairs on a syntax error")
	}

	if state.Bool("tests_passed") {
		t.Fatal("a syntactically invalid implementation must not report tests passing")
	}

	if state.String("pr_url") != "" {
		t.Fatal("no pull request should be opened when the build never succeeds")
	}
}

// requirePython skips the test when the toolchain's actual binary (python3 — not the
// unqualified `python`, which PEP 394 does not guarantee to exist) is unavailable.
func requirePython(t *testing.T) {
	t.Helper()

	requireBinaries(t)

	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
}

// newPythonFixtureRepo creates a git repository with add implemented and subtract
// absent, and no third-party dependency declared — so install_deps has nothing to do
// and the run exercises the stdlib-unittest fallback path.
func newPythonFixtureRepo(t *testing.T) string {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "widget")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{
		// setup.cfg is a detection marker with no packaging metadata, deliberately:
		// pythonInstall only resolves an install command for requirements.txt,
		// pyproject.toml, or setup.py, so this repo is detected as Python but
		// install_deps has nothing to do — the run stays fully offline and
		// hermetic, exercising the stdlib-unittest fallback path.
		"setup.cfg": "[metadata]\nname = widget\n",
		"widget.py": "def add(a, b):\n    return a + b\n",
		"test_add.py": "import unittest\nfrom widget import add\n\n" +
			"class TestAdd(unittest.TestCase):\n" +
			"    def test_add(self):\n" +
			"        self.assertEqual(add(2, 3), 5)\n",
	}

	for name, content := range files {
		if err := os.WriteFile(
			filepath.Join(dir, name), []byte(content), 0o644,
		); err != nil {
			t.Fatal(err)
		}
	}

	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append(
			[]string{"-c", "user.email=t@example.test", "-c", "user.name=test"},
			args...,
		)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}

	git("init", "--quiet", "-b", "main")
	git("add", "-A")
	git("commit", "--quiet", "-m", "initial")

	return dir
}
