package node

import (
	"context"
	"fmt"
	"strings"

	"github.com/sumittiware/code-minions/internal/execution"
	"github.com/sumittiware/code-minions/internal/patchutil"
	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// State context keys shared across the TDD phases.
const (
	// KeyTestFilesWritten lists test files authored during the red phase.
	KeyTestFilesWritten = "test_files_written"

	// KeyImplTouchedTests lists test files modified during the implementation or
	// repair phase.
	//
	// Under TDD this is the signal that matters most: an agent that "fixes" a
	// failing test by weakening it has defeated the point of writing the test
	// first. Modifying tests is permitted — sometimes the first test really was
	// wrong — but it is recorded here, logged, and disclosed in the pull request
	// so a reviewer sees it rather than having to infer it from the diff.
	KeyImplTouchedTests = "impl_touched_test_files"

	// KeySourceFilesWritten lists non-test files the implementation changed.
	KeySourceFilesWritten = "source_files_written"
)

// phase describes which TDD phase a node is applying a patch in.
type phase int

const (
	// phaseRed authors tests, before any implementation exists.
	phaseRed phase = iota

	// phaseGreen writes implementation to make the failing tests pass.
	phaseGreen
)

// applyPatch applies a model-authored patch and records what it touched.
func applyPatch(
	ctx context.Context,
	execCtx *execution.ExecutionContext,
	state *workflow.State,
	p phase,
	patch string,
) error {

	res, err := execCtx.Tools.Run(
		ctx, state.CurrentNode, "apply_patch", tools.ToolInput{
			"workspace": execCtx.Workspace.RepoPath(),
			"patch":     patch,
		},
	)
	if err != nil {
		return fmt.Errorf("apply patch: %w", err)
	}

	testFiles, sourceFiles := patchutil.PartitionTestFiles(
		res.Strings("files_modified"),
	)

	switch p {
	case phaseRed:
		state.AppendStrings(KeyTestFilesWritten, testFiles...)

		// Writing production code during the red phase means the test was not
		// actually written first.
		if len(sourceFiles) > 0 {
			state.AppendStrings(KeySourceFilesWritten, sourceFiles...)
			logf(execCtx, state.CurrentNode,
				"note: red phase also changed non-test files: %s",
				strings.Join(sourceFiles, ", "),
			)
		}

	case phaseGreen:
		state.AppendStrings(KeySourceFilesWritten, sourceFiles...)

		if len(testFiles) > 0 {
			state.AppendStrings(KeyImplTouchedTests, testFiles...)
			logf(execCtx, state.CurrentNode,
				"warning: implementation phase modified test files: %s",
				strings.Join(testFiles, ", "),
			)
		}
	}

	return nil
}
