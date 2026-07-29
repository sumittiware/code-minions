package node

import (
	"context"
	"fmt"

	"github.com/sumittiware/code-minions/internal/contextbuilder"
	"github.com/sumittiware/minioncore/workflow"
)

// PlannerNode asks the model for a test-first plan.
//
// The plan is expressed as the test cases that will demonstrate the requested
// behavior, not as a list of files to edit. That ordering is the whole point of
// test-driven development: deciding what observable behavior is missing forces the
// requirement to be pinned down before any implementation is written, and it gives
// the following node a concrete specification to author tests from.
type PlannerNode struct{}

func (n *PlannerNode) Name() string {
	return "planner"
}

func (n *PlannerNode) Run(
	ctx context.Context,
	state *workflow.State,
) error {
	execCtx, err := execContext(ctx)
	if err != nil {
		return err
	}

	task, err := state.RequireString("task")
	if err != nil {
		return err
	}

	changeContext, err := changeContextFrom(state)
	if err != nil {
		return err
	}

	language := languageOf(state)
	testFileHint := testConventionsOf(state)

	prompt := fmt.Sprintf(`You are a planning agent working test-first in a %s repository.

Task:
%s

Repository structure:
%s

Relevant files:
%s

Existing build or test output:
%s

Plan this change as test-driven development. Decide what observable behavior is
missing or wrong, and express the plan as the test cases that will prove it.

Test conventions in this repository:
%s

Return only JSON of this shape:
{
  "behavior": "one sentence describing the behavior being added or fixed",
  "test_cases": [
    {
      "name": "name of the test function",
      "file": "path to the test file",
      "asserts": "what this test asserts, and the inputs and expected output"
    }
  ],
  "implementation": "a sentence or two on how production code will satisfy the tests",
  "existing_coverage": "name any existing failing test that already covers this, or empty"
}

Rules:
- Every test case must fail before the implementation exists. A test that passes
  against the current code proves nothing.
- Prefer one focused test case over several broad ones.
- Test files only in "file"; production code is written in a later step.`,
		language,
		task,
		changeContext.RepoMap,
		formatSnippets(changeContext.Snippets),
		orNone(changeContext.TestOutput),
		testFileHint,
	)

	plan, err := execCtx.LLM.Complete(ctx, prompt)
	if err != nil {
		return fmt.Errorf("planner: %w", err)
	}

	state.Set("plan", plan)

	logf(execCtx, n.Name(), "test-first plan generated (%d chars)", len(plan))

	return nil
}

// changeContextFrom reads the context assembled by build_context_for_change.
func changeContextFrom(state *workflow.State) (*contextbuilder.Context, error) {
	v, ok := state.Context["change_context"]
	if !ok || v == nil {
		return nil, fmt.Errorf("change context not found")
	}

	cc, ok := v.(*contextbuilder.Context)
	if !ok {
		return nil, fmt.Errorf("change context has unexpected type %T", v)
	}

	return cc, nil
}

// formatSnippets renders file snippets for inclusion in a prompt.
func formatSnippets(snippets []contextbuilder.Snippet) string {
	if len(snippets) == 0 {
		return "(none)"
	}

	var out string
	for _, s := range snippets {
		out += "File: " + s.FilePath + "\n" + s.Content + "\n\n"
	}

	return out
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}
