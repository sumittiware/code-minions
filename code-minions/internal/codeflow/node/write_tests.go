package node

import (
	"context"
	"fmt"
	"strings"

	"github.com/sumittiware/minioncore/workflow"
)

// KeyTestAttempts counts red-phase authoring attempts.
//
// This loop is separate from State.RetryCount, which belongs to the green-phase
// repair loop. Both can run in one task, so they need independent budgets.
const KeyTestAttempts = "test_attempts"

// WriteTestsNode authors the failing tests that specify the requested behavior.
//
// This is the red phase. It runs before any implementation, so the tests it writes
// are expected not to pass — verify_red enforces that.
type WriteTestsNode struct {
	// MaxAttempts bounds how many times the red phase may be re-attempted when the
	// authored test does not actually fail.
	MaxAttempts int
}

func (n *WriteTestsNode) Name() string {
	return "write_tests"
}

func (n *WriteTestsNode) Run(
	ctx context.Context,
	state *workflow.State,
) error {
	execCtx, err := execContext(ctx)
	if err != nil {
		return err
	}

	limit := n.MaxAttempts
	if limit <= 0 {
		limit = 2
	}

	attempt := state.Int(KeyTestAttempts)
	if attempt >= limit {
		return fmt.Errorf(
			"could not produce a failing test after %d attempt(s): the test either "+
				"passed without any implementation or was not valid %s. If this task "+
				"is a mechanical change (dependency bump, rename, refactor) there may "+
				"be no meaningful test to write first, and test-driven mode is not a "+
				"good fit for it",
			attempt, languageOf(state),
		)
	}

	state.Set(KeyTestAttempts, attempt+1)

	task, err := state.RequireString("task")
	if err != nil {
		return err
	}

	plan, err := state.RequireString("plan")
	if err != nil {
		return err
	}

	changeContext, err := changeContextFrom(state)
	if err != nil {
		return err
	}

	prompt := fmt.Sprintf(`You are writing %s tests first, before any implementation exists.

Task:
%s

Test-first plan:
%s

Repository structure:
%s

Relevant files:
%s

Test conventions in this repository:
%s

%s

Write the test cases from the plan. Return a unified diff that applies with
`+"`git apply`"+` from the repository root, using a/ and b/ path prefixes.

Rules:
- Modify or create ONLY test files. Do not write production code; a later step does that.
- The tests MUST fail against the current code. A test that already passes proves
  nothing and this step will be rejected.
- It is correct and expected for the test to reference a function or type that does
  not exist yet; the resulting error is a valid failing state.
- Match the module, package, and import conventions of the surrounding files.
- Return ONLY the diff, with no prose and no code fences.`,
		languageOf(state),
		task,
		plan,
		changeContext.RepoMap,
		formatSnippets(changeContext.Snippets),
		testConventionsOf(state),
		redFeedback(state),
	)

	patch, err := execCtx.LLM.Complete(ctx, prompt)
	if err != nil {
		return fmt.Errorf("write_tests: %w", err)
	}

	state.Set("patch", patch)

	if execCtx.Logger != nil {
		execCtx.Logger.Patch(attempt, patch)
	}

	if err := applyPatch(ctx, execCtx, state, phaseRed, patch); err != nil {
		return err
	}

	logf(execCtx, n.Name(),
		"attempt %d: wrote tests %s",
		attempt+1, strings.Join(state.Strings(KeyTestFilesWritten), ", "),
	)

	return nil
}

// redFeedback explains why the previous red-phase attempt was rejected, so a retry
// is informed rather than a blind re-roll.
func redFeedback(state *workflow.State) string {
	reason := state.String(KeyRedRejection)
	if reason == "" {
		return ""
	}

	return "Your previous attempt was rejected:\n" + reason +
		"\nWrite a sharper test that genuinely fails against the current code.\n"
}
