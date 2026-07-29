package codetools

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/sourcegraph/go-diff/diff"
	"github.com/sumittiware/code-minions/internal/patchutil"
	"github.com/sumittiware/minioncore/tools"
)

// Default patch limits. A legitimate single-task patch is small; anything much
// larger is a runaway model rather than a fix worth applying.
const (
	defaultMaxPatchFiles = 25
	defaultMaxPatchLines = 2000
)

// deniedPathPrefixes are workspace-relative prefixes an agent patch may never
// touch: repository plumbing, CI definitions, and this service's own config.
var deniedPathPrefixes = []string{
	".git/",
	".github/",
	"configs/",
}

// deniedNamePatterns match against a file's base name to keep credentials and
// key material out of agent-authored diffs.
var deniedNamePatterns = []string{
	"*.pem",
	"*.key",
	"*.p12",
	"*.pfx",
	"id_rsa*",
	".env",
	".env.*",
	"*_key",
	"*_key.*",
}

// ApplyPatchTool applies a unified diff to the task workspace using `git apply`.
//
// Application is delegated to git rather than hand-rolled: a diff applier has to
// handle hunk context matching, offset drift across hunks, renames, and file
// creation/deletion, and getting any of that subtly wrong silently corrupts the
// tree. This is a deterministic step, so it should use the tool that is already
// correct.
type ApplyPatchTool struct {
	// MaxFiles and MaxLines cap patch size; zero means use the defaults.
	MaxFiles int
	MaxLines int
}

func (t *ApplyPatchTool) Name() string {
	return "apply_patch"
}

func (t *ApplyPatchTool) RequiredCapability() tools.Capability {
	return tools.CapWriteFile
}

func (t *ApplyPatchTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	workspace, err := stringInput(input, "workspace")
	if err != nil {
		return nil, err
	}

	rawPatch, err := stringInput(input, "patch")
	if err != nil {
		return nil, err
	}

	patchStr, err := patchutil.Extract(rawPatch)
	if err != nil {
		return nil, err
	}

	fileDiffs, err := diff.ParseMultiFileDiff([]byte(patchStr))
	if err != nil {
		return nil, fmt.Errorf("invalid diff: %w", err)
	}

	targets, err := t.validate(workspace, fileDiffs)
	if err != nil {
		return nil, err
	}

	if err := t.gitApply(ctx, workspace, patchStr); err != nil {
		return nil, err
	}

	return tools.ToolOutput{
		"status":         "patch applied",
		"files_modified": targets,
	}, nil
}

// validate enforces size limits and path policy before anything is written.
func (t *ApplyPatchTool) validate(
	workspace string,
	fileDiffs []*diff.FileDiff,
) ([]string, error) {

	maxFiles := t.MaxFiles
	if maxFiles <= 0 {
		maxFiles = defaultMaxPatchFiles
	}

	maxLines := t.MaxLines
	if maxLines <= 0 {
		maxLines = defaultMaxPatchLines
	}

	if len(fileDiffs) == 0 {
		return nil, fmt.Errorf("invalid patch: no file diffs")
	}

	if len(fileDiffs) > maxFiles {
		return nil, fmt.Errorf(
			"patch touches %d files, limit is %d",
			len(fileDiffs), maxFiles,
		)
	}

	changedLines := 0
	targets := make([]string, 0, len(fileDiffs))

	for _, fd := range fileDiffs {
		if len(fd.Hunks) == 0 {
			return nil, fmt.Errorf("invalid patch: no hunks for %s", fd.NewName)
		}

		for _, h := range fd.Hunks {
			for _, line := range strings.Split(string(h.Body), "\n") {
				if strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-") {
					changedLines++
				}
			}
		}

		rel, err := patchTargetPath(fd)
		if err != nil {
			return nil, err
		}

		// A deletion has no new path to police; the old path was already checked.
		if rel == "" {
			continue
		}

		if err := checkPathPolicy(rel); err != nil {
			return nil, err
		}

		if err := checkWithinWorkspace(workspace, rel); err != nil {
			return nil, err
		}

		targets = append(targets, rel)
	}

	if changedLines > maxLines {
		return nil, fmt.Errorf(
			"patch changes %d lines, limit is %d",
			changedLines, maxLines,
		)
	}

	return targets, nil
}

// patchTargetPath returns the workspace-relative path a file diff writes to, or
// "" for a deletion.
func patchTargetPath(fd *diff.FileDiff) (string, error) {
	newName := stripDiffPrefix(fd.NewName)
	oldName := stripDiffPrefix(fd.OrigName)

	if newName == "" && oldName == "" {
		return "", fmt.Errorf("invalid patch: missing target file")
	}

	// git renders deletions as a /dev/null destination.
	if newName == "" || newName == "dev/null" {
		if oldName == "" {
			return "", fmt.Errorf("invalid patch: missing target file")
		}
		if err := checkPathPolicy(oldName); err != nil {
			return "", err
		}
		return "", nil
	}

	return newName, nil
}

// stripDiffPrefix removes the leading a/ or b/ that unified diffs carry.
func stripDiffPrefix(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "/dev/null" {
		return ""
	}

	for _, p := range []string{"a/", "b/"} {
		if strings.HasPrefix(name, p) {
			return strings.TrimPrefix(name, p)
		}
	}

	return name
}

// checkPathPolicy rejects paths an agent patch is not allowed to modify.
func checkPathPolicy(rel string) error {
	clean := path.Clean(filepath.ToSlash(rel))

	for _, prefix := range deniedPathPrefixes {
		if clean == strings.TrimSuffix(prefix, "/") ||
			strings.HasPrefix(clean, prefix) {
			return fmt.Errorf("patch may not modify %s", clean)
		}
	}

	base := path.Base(clean)

	for _, pattern := range deniedNamePatterns {
		ok, err := path.Match(pattern, base)
		if err != nil {
			return fmt.Errorf("bad deny pattern %q: %w", pattern, err)
		}
		if ok {
			return fmt.Errorf("patch may not modify %s", clean)
		}
	}

	return nil
}

// checkWithinWorkspace verifies rel resolves inside workspace.
//
// This deliberately uses filepath.Rel rather than a string prefix comparison:
// a prefix check accepts "/tmp/ws-evil" for a workspace of "/tmp/ws".
func checkWithinWorkspace(workspace, rel string) error {
	if filepath.IsAbs(rel) {
		return fmt.Errorf("unsafe path (absolute): %s", rel)
	}

	absWorkspace, err := filepath.Abs(workspace)
	if err != nil {
		return fmt.Errorf("resolve workspace: %w", err)
	}

	absTarget, err := filepath.Abs(filepath.Join(absWorkspace, rel))
	if err != nil {
		return fmt.Errorf("resolve target: %w", err)
	}

	relPath, err := filepath.Rel(absWorkspace, absTarget)
	if err != nil {
		return fmt.Errorf("unsafe path: %s", rel)
	}

	if relPath == ".." || strings.HasPrefix(relPath, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("unsafe path (escapes workspace): %s", rel)
	}

	// Reject a symlinked parent that would redirect the write outside the
	// workspace. Both sides are resolved before comparing, because the workspace
	// root itself often sits behind a symlink (on macOS /var -> /private/var), and
	// comparing a resolved child against an unresolved root rejects everything.
	// A missing parent is fine: git creates it.
	parent := filepath.Dir(absTarget)

	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		// Parent does not exist yet; the lexical check above already applies.
		return nil
	}

	resolvedWorkspace, err := filepath.EvalSymlinks(absWorkspace)
	if err != nil {
		resolvedWorkspace = absWorkspace
	}

	relResolved, err := filepath.Rel(resolvedWorkspace, resolvedParent)
	if err != nil ||
		relResolved == ".." ||
		strings.HasPrefix(relResolved, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("unsafe path (symlink escapes workspace): %s", rel)
	}

	return nil
}

// gitApply writes the patch to a temp file and applies it with git, checking
// first so a rejected patch leaves the tree untouched.
func (t *ApplyPatchTool) gitApply(
	ctx context.Context,
	workspace string,
	patchStr string,
) error {

	f, err := os.CreateTemp("", "minion-patch-*.diff")
	if err != nil {
		return fmt.Errorf("create patch file: %w", err)
	}
	defer os.Remove(f.Name())

	if _, err := f.WriteString(patchStr); err != nil {
		f.Close()
		return fmt.Errorf("write patch file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close patch file: %w", err)
	}

	args := []string{"--whitespace=nowarn", f.Name()}

	if out, err := runGit(ctx, workspace, append([]string{"apply", "--check"}, args...)...); err != nil {
		return fmt.Errorf("patch does not apply cleanly: %s: %w", strings.TrimSpace(out), err)
	}

	if out, err := runGit(ctx, workspace, append([]string{"apply"}, args...)...); err != nil {
		return fmt.Errorf("git apply failed: %s: %w", strings.TrimSpace(out), err)
	}

	return nil
}

// runGit runs a git subcommand inside dir and returns its combined output.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir

	out, err := cmd.CombinedOutput()
	return string(out), err
}
