package contextbuilder

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/sumittiware/code-minions/internal/execution"
	"github.com/sumittiware/code-minions/internal/toolchain"
	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// maxSnippets bounds how many files are inlined into a prompt.
const maxSnippets = 5

type Builder struct {
	Tools *tools.Executor

	// Toolchain supplies the language-specific pattern for pulling file paths out of
	// build and test output. When nil, candidate files come only from the keyword
	// search, which is a weaker signal but not a failure.
	Toolchain *toolchain.Toolchain
}

// Context is the material assembled for a model call.
type Context struct {
	// Request is the human's original ask. Without it the model has no statement
	// of intent, only a repo tree and whatever the tests happen to say.
	Request string

	// Language names the repository's language, so prompts built from this context
	// address the right one.
	Language string

	RepoMap    string
	TestOutput string
	Snippets   []Snippet
}

type Snippet struct {
	FilePath string
	Content  string
}

func (b *Builder) Build(
	ctx context.Context,
	execCtx *execution.ExecutionContext,
	state *workflow.State,
) (*Context, error) {

	if execCtx == nil || execCtx.Workspace == nil {
		return nil, fmt.Errorf("workspace not initialized")
	}

	workspace := execCtx.Workspace.Path
	node := state.CurrentNode

	repoMapRes, err := b.Tools.Run(ctx, node, "repo_map", tools.ToolInput{
		"workspace": workspace,
	})
	if err != nil {
		return nil, fmt.Errorf("repo_map: %w", err)
	}

	testOutput := state.String("test_output")

	language := state.String("language")
	if language == "" && b.Toolchain != nil {
		language = b.Toolchain.Language
	}

	built := &Context{
		Request:    state.String("task"),
		Language:   language,
		RepoMap:    repoMapRes.String("repo_map"),
		TestOutput: testOutput,
	}

	candidates, err := b.candidateFiles(ctx, node, workspace, state, testOutput)
	if err != nil {
		return nil, err
	}

	built.Snippets = b.readSnippets(ctx, node, workspace, candidates)

	return built, nil
}

// candidateFiles picks which files to inline, preferring files the compiler or
// test run actually named over a keyword search.
func (b *Builder) candidateFiles(
	ctx context.Context,
	node string,
	workspace string,
	state *workflow.State,
	testOutput string,
) ([]string, error) {

	seen := map[string]bool{}
	var files []string

	add := func(path string) {
		path = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(path)), "./")
		if path == "" || seen[path] || len(files) >= maxSnippets {
			return
		}
		seen[path] = true
		files = append(files, path)
	}

	// Files named in failure output are the highest-signal starting point: the
	// toolchain has already pointed at them.
	if b.Toolchain != nil {
		for _, ref := range b.Toolchain.FileRefs(testOutput) {
			add(ref)
		}
	}

	if len(files) >= maxSnippets {
		return files, nil
	}

	query := state.String("bug_hint")
	if query == "" {
		return files, nil
	}

	searchRes, err := b.Tools.Run(ctx, node, "search_code", tools.ToolInput{
		"workspace": workspace,
		"query":     query,
	})
	if err != nil {
		return nil, fmt.Errorf("search_code: %w", err)
	}

	for _, line := range strings.Split(searchRes.String("results"), "\n") {
		if line == "" {
			continue
		}
		// grep -n output is "path:line:match".
		if i := strings.Index(line, ":"); i > 0 {
			add(line[:i])
		}
	}

	return files, nil
}

// readSnippets loads file contents, skipping any that cannot be read.
func (b *Builder) readSnippets(
	ctx context.Context,
	node string,
	workspace string,
	files []string,
) []Snippet {

	var snippets []Snippet

	for _, file := range files {
		res, err := b.Tools.Run(ctx, node, "read_file", tools.ToolInput{
			"workspace": workspace,
			"path":      file,
		})
		if err != nil {
			// A single unreadable file should not sink the whole run; the model
			// can still work from the remaining context.
			continue
		}

		snippets = append(snippets, Snippet{
			FilePath: file,
			Content:  res.String("content"),
		})
	}

	return snippets
}

// BuildPrompt renders the context into a green-phase repair prompt.
//
// The tests are treated as the specification here: this prompt is used after a
// failing build or test run, which is exactly the moment a model is most tempted to
// weaken the test instead of fixing the code.
func BuildPrompt(c *Context) string {

	var b strings.Builder

	language := c.Language
	if language == "" {
		language = "source"
	}

	b.WriteString(
		"You are fixing production code in a " + language +
			" repository so that its existing tests pass.\n\n",
	)

	if c.Request != "" {
		b.WriteString("Requested change:\n")
		b.WriteString(c.Request)
		b.WriteString("\n\n")
	}

	if c.RepoMap != "" {
		b.WriteString("Repository structure:\n")
		b.WriteString(c.RepoMap)
		b.WriteString("\n\n")
	}

	if c.TestOutput != "" {
		b.WriteString("Failing build or test output:\n")
		b.WriteString(c.TestOutput)
		b.WriteString("\n\n")
	}

	if len(c.Snippets) > 0 {
		b.WriteString("Relevant files:\n")

		for _, s := range c.Snippets {
			b.WriteString("File: ")
			b.WriteString(s.FilePath)
			b.WriteString("\n")
			b.WriteString(s.Content)
			b.WriteString("\n\n")
		}
	}

	b.WriteString(
		"Fix the production code so the tests pass.\n\n" +
			"Rules:\n" +
			"- Do NOT modify, weaken, skip, or delete the tests. They are the " +
			"specification; if they fail, the implementation is wrong.\n" +
			"- Make the smallest change that fixes the failure.\n\n" +
			"Return ONLY a unified diff patch that applies with `git apply` from the " +
			"repository root, using a/ and b/ path prefixes. No prose, no code fences.",
	)

	return b.String()
}
