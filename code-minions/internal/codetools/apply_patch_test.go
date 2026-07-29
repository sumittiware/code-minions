package codetools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sumittiware/minioncore/tools"
)

// TestCheckWithinWorkspace covers the prefix-comparison flaw that a
// strings.HasPrefix check has: "/tmp/ws-evil" shares a string prefix with
// "/tmp/ws" but is a different directory.
func TestCheckWithinWorkspace(t *testing.T) {
	base := t.TempDir()

	tests := []struct {
		name    string
		rel     string
		wantErr bool
	}{
		{name: "simple file", rel: "main.go"},
		{name: "nested file", rel: "internal/foo/bar.go"},
		{name: "dot prefixed", rel: "./main.go"},
		{name: "parent escape", rel: "../evil.go", wantErr: true},
		{name: "deep parent escape", rel: "a/b/../../../evil.go", wantErr: true},
		{name: "absolute path", rel: "/etc/passwd", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := checkWithinWorkspace(base, tc.rel)

			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %q", tc.rel)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.rel, err)
			}
		})
	}
}

// TestCheckWithinWorkspaceSiblingPrefix is the specific regression: a sibling
// directory sharing a name prefix must be rejected.
func TestCheckWithinWorkspaceSiblingPrefix(t *testing.T) {
	parent := t.TempDir()

	workspace := filepath.Join(parent, "ws")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(parent, "ws-evil"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := checkWithinWorkspace(workspace, "../ws-evil/x.go"); err == nil {
		t.Fatal("expected sibling directory with shared prefix to be rejected")
	}
}

// TestCheckWithinWorkspaceRejectsSymlinkEscape verifies the symlink guard still
// catches a real escape. The lexical check alone passes here: "link/x.go" contains
// no "..", so only resolving the symlink reveals that it leaves the workspace.
func TestCheckWithinWorkspaceRejectsSymlinkEscape(t *testing.T) {
	parent := t.TempDir()

	workspace := filepath.Join(parent, "ws")
	outside := filepath.Join(parent, "outside")

	for _, dir := range []string{workspace, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	link := filepath.Join(workspace, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	if err := checkWithinWorkspace(workspace, "link/x.go"); err == nil {
		t.Fatal("expected a symlink leaving the workspace to be rejected")
	}

	// A symlink that stays inside the workspace is fine.
	inner := filepath.Join(workspace, "real")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}

	innerLink := filepath.Join(workspace, "inner-link")
	if err := os.Symlink(inner, innerLink); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	if err := checkWithinWorkspace(workspace, "inner-link/x.go"); err != nil {
		t.Fatalf("in-workspace symlink should be allowed, got %v", err)
	}
}

func TestCheckPathPolicy(t *testing.T) {
	denied := []string{
		".git/config",
		".github/workflows/ci.yml",
		"configs/config.yaml",
		"secrets/server.pem",
		"deploy/tls.key",
		".env",
		".env.production",
		"id_rsa",
	}

	for _, p := range denied {
		if err := checkPathPolicy(p); err == nil {
			t.Errorf("expected %q to be denied", p)
		}
	}

	allowed := []string{
		"main.go",
		"internal/foo/bar.go",
		"docs/readme.md",
		"pkg/keyring/keyring.go",
	}

	for _, p := range allowed {
		if err := checkPathPolicy(p); err != nil {
			t.Errorf("expected %q to be allowed, got %v", p, err)
		}
	}
}

// TestApplyPatchMultiHunk is the regression test for patch application. A
// hand-rolled applier that inserts a hunk's lines without removing the "-" lines
// silently duplicates content; git apply must produce exactly the target file.
func TestApplyPatchMultiHunk(t *testing.T) {
	requireGit(t)

	repo := initRepo(t, "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\n")

	patch := `--- a/file.txt
+++ b/file.txt
@@ -1,3 +1,3 @@
 one
-two
+TWO
 three
@@ -6,3 +6,3 @@
 six
-seven
+SEVEN
 eight
`

	tool := &ApplyPatchTool{}

	if _, err := tool.Execute(context.Background(), tools.ToolInput{
		"workspace": repo,
		"patch":     patch,
	}); err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	got := readFile(t, filepath.Join(repo, "file.txt"))
	want := "one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight\n"

	if got != want {
		t.Fatalf("content mismatch\ngot:\n%q\nwant:\n%q", got, want)
	}
}

// TestApplyPatchRejectsDeniedPath ensures policy is enforced before any write.
func TestApplyPatchRejectsDeniedPath(t *testing.T) {
	requireGit(t)

	repo := initRepo(t, "hello\n")

	patch := `--- a/.github/workflows/ci.yml
+++ b/.github/workflows/ci.yml
@@ -1 +1 @@
-on: push
+on: pull_request
`

	tool := &ApplyPatchTool{}

	_, err := tool.Execute(context.Background(), tools.ToolInput{
		"workspace": repo,
		"patch":     patch,
	})
	if err == nil {
		t.Fatal("expected denied path to be rejected")
	}

	if !strings.Contains(err.Error(), "may not modify") {
		t.Fatalf("expected policy error, got %v", err)
	}
}

func TestApplyPatchRejectsFileLimit(t *testing.T) {
	requireGit(t)

	repo := initRepo(t, "x\n")

	patch := `--- a/a.txt
+++ b/a.txt
@@ -1 +1 @@
-x
+y
--- a/b.txt
+++ b/b.txt
@@ -1 +1 @@
-x
+y
`

	tool := &ApplyPatchTool{MaxFiles: 1}

	_, err := tool.Execute(context.Background(), tools.ToolInput{
		"workspace": repo,
		"patch":     patch,
	})
	if err == nil || !strings.Contains(err.Error(), "limit is 1") {
		t.Fatalf("expected file limit error, got %v", err)
	}
}

// TestApplyPatchMissingInput verifies a missing key is an error rather than a
// panic, since tool input is partly model-driven.
func TestApplyPatchMissingInput(t *testing.T) {
	tool := &ApplyPatchTool{}

	if _, err := tool.Execute(context.Background(), tools.ToolInput{}); err == nil {
		t.Fatal("expected error for missing input")
	}
}

func requireGit(t *testing.T) {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
}

func initRepo(t *testing.T, contents string) string {
	t.Helper()

	dir := t.TempDir()

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}

	run("init", "--quiet")

	if err := os.WriteFile(
		filepath.Join(dir, "file.txt"), []byte(contents), 0o644,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, "a.txt"), []byte("x\n"), 0o644,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, "b.txt"), []byte("x\n"), 0o644,
	); err != nil {
		t.Fatal(err)
	}

	return dir
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}
