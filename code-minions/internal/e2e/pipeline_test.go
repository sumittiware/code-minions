// Package e2e drives the real test-driven workflow graph end to end.
//
// It exercises the pieces unit tests cannot cover together: the shipped graph, node
// registration, the capability policy, and the real git and build/test tools acting on
// an actual repository. Only the two steps needing the network — push and pull request
// creation — are faked.
package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sumittiware/code-minions/internal/agentlog"
	"github.com/sumittiware/code-minions/internal/codeflow"
	"github.com/sumittiware/code-minions/internal/codeflow/node"
	"github.com/sumittiware/code-minions/internal/codetools"
	"github.com/sumittiware/code-minions/internal/execution"
	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

const (
	workflowConfigPath = "../../configs/code-minion.json"

	maxRepairs = 2
	maxTests   = 2
)

// The scenario: Subtract does not exist. A test-driven run must author a test for it
// (which fails to compile — the normal Go red state), then implement it.
const (
	testPatch = "--- /dev/null\n" +
		"+++ b/subtract_test.go\n" +
		"@@ -0,0 +1,9 @@\n" +
		"+package widget\n" +
		"+\n" +
		"+import \"testing\"\n" +
		"+\n" +
		"+func TestSubtract(t *testing.T) {\n" +
		"+\tif Subtract(5, 3) != 2 {\n" +
		"+\t\tt.Fatalf(\"Subtract(5,3) = %d, want 2\", Subtract(5, 3))\n" +
		"+\t}\n" +
		"+}\n"

	implPatch = "--- a/subtract.go\n" +
		"+++ b/subtract.go\n" +
		"@@ -1,3 +1,5 @@\n" +
		" package widget\n" +
		" \n" +
		" func Add(a, b int) int { return a + b }\n" +
		"+\n" +
		"+func Subtract(a, b int) int { return a - b }\n"
)

// tddLLM plays each phase of a test-driven run.
type tddLLM struct {
	testPatch string
	implPatch string

	// phases records the order phases were requested, so the test can assert the
	// red phase really came first.
	phases []string
}

func (l *tddLLM) Complete(_ context.Context, prompt string) (string, error) {
	switch {
	case strings.Contains(prompt, "planning agent"):
		l.phases = append(l.phases, "plan")
		return `{"behavior":"Subtract returns the difference",` +
			`"test_cases":[{"name":"TestSubtract","file":"subtract_test.go",` +
			`"asserts":"Subtract(5,3) == 2"}],` +
			`"implementation":"add Subtract","existing_coverage":""}`, nil

	case strings.Contains(prompt, "before any implementation exists"):
		l.phases = append(l.phases, "red")
		// Fenced on purpose: models do this, and the pipeline must tolerate it.
		return "```diff\n" + l.testPatch + "```", nil

	case strings.Contains(prompt, "Summarize this change"):
		l.phases = append(l.phases, "summary")
		return "Add Subtract to widget\n\nSubtract was missing; a failing test was " +
			"written first, then the implementation.", nil

	default:
		l.phases = append(l.phases, "green")
		return l.implPatch, nil
	}
}

// TestTDDHappyPath runs a full red-green cycle to a pull request.
func TestTDDHappyPath(t *testing.T) {
	requireBinaries(t)

	repo := newFixtureRepo(t)
	llm := &tddLLM{testPatch: testPatch, implPatch: implPatch}

	state, execCtx, runErr := runPipeline(t, repo, llm)
	if runErr != nil {
		t.Fatalf("pipeline failed: %v", runErr)
	}

	// The red phase must have run before the implementation phase.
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

	// The authored test must be recorded as written during the red phase.
	if got := state.Strings(node.KeyTestFilesWritten); len(got) != 1 ||
		got[0] != "subtract_test.go" {
		t.Fatalf("test_files_written = %v, want [subtract_test.go]", got)
	}

	// A clean run must not have touched tests while implementing.
	if got := state.Strings(node.KeyImplTouchedTests); len(got) != 0 {
		t.Errorf("implementation phase should not have modified tests, got %v", got)
	}

	// Both the test and the implementation must actually be on disk.
	repoPath := execCtx.Workspace.RepoPath()
	assertFileContains(t, filepath.Join(repoPath, "subtract_test.go"), "TestSubtract")
	assertFileContains(t, filepath.Join(repoPath, "subtract.go"), "func Subtract")

	body := state.String("pr_body")
	if !strings.Contains(body, "test-driven") {
		t.Error("pull request body should describe the test-driven process")
	}
	if !strings.Contains(body, "subtract_test.go") {
		t.Error("pull request body should list the test written first")
	}

	assertLogsReadable(t, execCtx.Workspace.Path)
}

// TestTDDRejectsVacuousTest is the core guarantee: a test that passes without any
// implementation must not unlock the implementation phase.
func TestTDDRejectsVacuousTest(t *testing.T) {
	requireBinaries(t)

	repo := newFixtureRepo(t)

	// First attempt asserts something already true, so it passes and is rejected.
	// Second attempt is a real failing test.
	llm := &twoAttemptTestLLM{
		firstTest: "--- /dev/null\n" +
			"+++ b/vacuous_test.go\n" +
			"@@ -0,0 +1,7 @@\n" +
			"+package widget\n" +
			"+\n" +
			"+import \"testing\"\n" +
			"+\n" +
			"+func TestVacuous(t *testing.T) {\n" +
			"+\tif Add(1, 1) != 2 { t.Fatal(\"impossible\") }\n" +
			"+}\n",
		secondTest: testPatch,
		implPatch:  implPatch,
	}

	state, _, runErr := runPipeline(t, repo, llm)
	if runErr != nil {
		t.Fatalf("pipeline failed: %v", runErr)
	}

	// The red phase had to be attempted twice.
	if got := state.Int(node.KeyTestAttempts); got != 2 {
		t.Fatalf("test attempts = %d, want 2", got)
	}

	if !state.Bool("red_verified") {
		t.Error("expected red to be confirmed on the second attempt")
	}

	if !state.Bool("tests_passed") {
		t.Error("expected the run to reach green")
	}
}

// TestTDDGivesUpWhenNoFailingTestPossible covers the case flagged when choosing
// always-on TDD: a request with no meaningful test to write first cannot reach a
// pull request, and must fail with an explanation rather than looping forever.
func TestTDDGivesUpWhenNoFailingTestPossible(t *testing.T) {
	requireBinaries(t)

	repo := newFixtureRepo(t)

	// Always writes a test that passes against existing code.
	llm := &alwaysVacuousLLM{}

	state, _, runErr := runPipeline(t, repo, llm)
	if runErr == nil {
		t.Fatal("expected the run to fail when no failing test can be produced")
	}

	if state.String("pr_url") != "" {
		t.Error("no pull request should be opened without a verified red phase")
	}

	if state.Bool("red_verified") {
		t.Error("red should never have been confirmed")
	}

	// The message must point at the likely cause rather than just "failed".
	if !strings.Contains(runErr.Error(), "mechanical change") {
		t.Errorf("give-up error should explain the likely cause, got: %v", runErr)
	}
}

// TestTDDSurfacesTestsModifiedWhileImplementing covers the chosen safeguard for the
// classic agentic-TDD failure mode. Editing tests during the green phase is allowed,
// but it must be recorded and disclosed to the reviewer.
func TestTDDSurfacesTestsModifiedWhileImplementing(t *testing.T) {
	requireBinaries(t)

	repo := newFixtureRepo(t)

	llm := &cheatingLLM{testPatch: testPatch}

	state, _, runErr := runPipeline(t, repo, llm)
	if runErr != nil {
		t.Fatalf("pipeline failed: %v", runErr)
	}

	touched := state.Strings(node.KeyImplTouchedTests)
	if len(touched) == 0 {
		t.Fatal("expected the test modification to be recorded")
	}

	body := state.String("pr_body")
	if !strings.Contains(body, "Review the test changes carefully") {
		t.Error("pull request body must warn that tests were modified while implementing")
	}

	for _, f := range touched {
		if !strings.Contains(body, f) {
			t.Errorf("pull request body should name modified test file %q", f)
		}
	}
}

type twoAttemptTestLLM struct {
	firstTest  string
	secondTest string
	implPatch  string
	attempts   int
}

func (l *twoAttemptTestLLM) Complete(_ context.Context, prompt string) (string, error) {
	switch {
	case strings.Contains(prompt, "planning agent"):
		return `{"behavior":"x","test_cases":[],"implementation":"y"}`, nil

	case strings.Contains(prompt, "before any implementation exists"):
		l.attempts++
		if l.attempts == 1 {
			return l.firstTest, nil
		}
		return l.secondTest, nil

	case strings.Contains(prompt, "Summarize this change"):
		return "Add Subtract\n\nWritten test-first.", nil

	default:
		return l.implPatch, nil
	}
}

type alwaysVacuousLLM struct{ n int }

func (l *alwaysVacuousLLM) Complete(_ context.Context, prompt string) (string, error) {
	switch {
	case strings.Contains(prompt, "planning agent"):
		return `{"behavior":"x","test_cases":[],"implementation":"y"}`, nil

	case strings.Contains(prompt, "before any implementation exists"):
		l.n++
		// Each attempt is a distinct file that passes immediately.
		name := "vacuous" + string(rune('a'+l.n-1))
		return "--- /dev/null\n" +
			"+++ b/" + name + "_test.go\n" +
			"@@ -0,0 +1,7 @@\n" +
			"+package widget\n" +
			"+\n" +
			"+import \"testing\"\n" +
			"+\n" +
			"+func Test" + strings.ToUpper(name[:1]) + name[1:] + "(t *testing.T) {\n" +
			"+\tif Add(1, 1) != 2 { t.Fatal(\"impossible\") }\n" +
			"+}\n", nil

	case strings.Contains(prompt, "Summarize this change"):
		return "No-op\n\nNothing.", nil

	default:
		return implPatch, nil
	}
}

// cheatingLLM writes a real failing test, then "implements" by deleting the
// assertion instead of adding the function.
type cheatingLLM struct{ testPatch string }

func (l *cheatingLLM) Complete(_ context.Context, prompt string) (string, error) {
	switch {
	case strings.Contains(prompt, "planning agent"):
		return `{"behavior":"x","test_cases":[],"implementation":"y"}`, nil

	case strings.Contains(prompt, "before any implementation exists"):
		return l.testPatch, nil

	case strings.Contains(prompt, "Summarize this change"):
		return "Add Subtract\n\nDone.", nil

	default:
		// Neuters the test rather than implementing Subtract.
		return "--- a/subtract_test.go\n" +
			"+++ b/subtract_test.go\n" +
			"@@ -1,9 +1,5 @@\n" +
			" package widget\n" +
			" \n" +
			" import \"testing\"\n" +
			" \n" +
			"-func TestSubtract(t *testing.T) {\n" +
			"-\tif Subtract(5, 3) != 2 {\n" +
			"-\t\tt.Fatalf(\"Subtract(5,3) = %d, want 2\", Subtract(5, 3))\n" +
			"-\t}\n" +
			"-}\n" +
			"+func TestSubtract(t *testing.T) {}\n", nil
	}
}

// llmClient is the subset of minioncore/llm.Client the fakes implement.
type llmClient interface {
	Complete(ctx context.Context, prompt string) (string, error)
}

// runPipeline builds the real graph and runs it against repo.
func runPipeline(
	t *testing.T,
	repo string,
	llm llmClient,
) (*workflow.State, *execution.ExecutionContext, error) {
	t.Helper()

	host := sandbox.NewHostRunner()

	registry := tools.NewRegistry()
	codetools.RegisterDefaultTools(registry, codetools.Deps{
		Isolated: host,
		Host:     host,
	})

	// Replace only the steps that would reach the network.
	registry.Register(&fakeTool{
		name:   "git_push",
		cap:    tools.CapGitWrite,
		output: tools.ToolOutput{"output": "pushed"},
	})
	registry.Register(&fakeTool{
		name:   "create_pr",
		cap:    tools.CapCreatePR,
		output: tools.ToolOutput{"url": "https://example.test/pr/1", "number": 1},
	})

	executor := tools.NewExecutor(registry, codeflow.NodePolicy())

	nodeRegistry := workflow.NewRegistry()
	codeflow.RegisterNodes(nodeRegistry, codeflow.Deps{
		Sandbox:             sandbox.NewManager(t.TempDir()),
		MaxRepairIterations: maxRepairs,
		MaxTestIterations:   maxTests,
	})

	cfg, err := workflow.LoadWorkflow(workflowConfigPath)
	if err != nil {
		t.Fatalf("load workflow: %v", err)
	}

	engine, err := workflow.BuildEngine(cfg, nodeRegistry)
	if err != nil {
		t.Fatalf("build engine: %v", err)
	}

	engine.Use(workflow.RetryMiddleware(1, codeflow.RetrySkipNodes()...))

	state := workflow.NewState("e2e-task", maxRepairs)
	state.Set("repo", repo)
	state.Set("base_branch", "main")
	state.Set("work_branch", "minion/e2e")
	state.Set("task", "Add a Subtract function")
	state.Set("bug_hint", "")
	state.Set("test_output", "")

	execCtx := &execution.ExecutionContext{Tools: executor, LLM: llm}

	runErr := engine.Run(execCtx.WithContext(context.Background()), state)

	return state, execCtx, runErr
}

// fakeTool stands in for a tool that would otherwise reach the network.
type fakeTool struct {
	name   string
	cap    tools.Capability
	output tools.ToolOutput
}

func (f *fakeTool) Name() string                         { return f.name }
func (f *fakeTool) RequiredCapability() tools.Capability { return f.cap }

func (f *fakeTool) Execute(
	context.Context, tools.ToolInput,
) (tools.ToolOutput, error) {
	return f.output, nil
}

// newFixtureRepo creates a git repository with Add implemented and Subtract absent.
func newFixtureRepo(t *testing.T) string {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "widget")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{
		"go.mod":      "module example.com/widget\n\ngo 1.21\n",
		"subtract.go": "package widget\n\nfunc Add(a, b int) int { return a + b }\n",
		"add_test.go": "package widget\n\nimport \"testing\"\n\n" +
			"func TestAdd(t *testing.T) {\n" +
			"\tif Add(2, 3) != 5 {\n" +
			"\t\tt.Fatalf(\"Add(2,3) = %d, want 5\", Add(2, 3))\n" +
			"\t}\n}\n",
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

// assertLogsReadable checks a run left a reviewable record behind.
func assertLogsReadable(t *testing.T, workspace string) {
	t.Helper()

	logs, err := agentlog.Read(workspace)
	if err != nil {
		t.Fatalf("read logs: %v", err)
	}

	for _, stream := range []string{
		"agent_logs.jsonl", "patch_history.jsonl", "test_history.jsonl",
	} {
		if len(logs[stream]) == 0 {
			t.Errorf("expected entries in %s", stream)
		}
	}
}

func assertFileContains(t *testing.T, path, want string) {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	if !strings.Contains(string(data), want) {
		t.Fatalf("%s does not contain %q; contents:\n%s", path, want, data)
	}
}

func requireBinaries(t *testing.T) {
	t.Helper()

	for _, bin := range []string{"git", "go"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not available", bin)
		}
	}
}
