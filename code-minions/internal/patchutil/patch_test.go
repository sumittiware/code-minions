package patchutil

import (
	"strings"
	"testing"
)

func TestExtract(t *testing.T) {
	const diffBody = "--- a/foo.go\n+++ b/foo.go\n@@ -1,3 +1,3 @@\n-old\n+new\n"

	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{
			name: "bare diff",
			raw:  diffBody,
			want: diffBody,
		},
		{
			name: "fenced with diff tag",
			raw:  "```diff\n" + diffBody + "```",
			want: diffBody,
		},
		{
			name: "fenced untagged",
			raw:  "```\n" + diffBody + "```",
			want: diffBody,
		},
		{
			name: "prose preamble then diff",
			raw:  "Here is the fix:\n\n" + diffBody,
			want: diffBody,
		},
		{
			name: "prose plus fence",
			raw:  "Sure! Here you go:\n\n```diff\n" + diffBody + "```\nLet me know.",
			want: diffBody,
		},
		{
			name: "unterminated fence",
			raw:  "```diff\n" + diffBody,
			want: diffBody,
		},
		{
			name: "diff --git header",
			raw:  "diff --git a/foo.go b/foo.go\n" + diffBody,
			want: "diff --git a/foo.go b/foo.go\n" + diffBody,
		},
		{
			name:    "empty",
			raw:     "   ",
			wantErr: true,
		},
		{
			name:    "no diff at all",
			raw:     "I could not determine how to fix this.",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Extract(tc.raw)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != tc.want {
				t.Fatalf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

// TestExtractAlwaysEndsWithNewline guards a git apply requirement: a patch whose
// final hunk line lacks a trailing newline is rejected as corrupt.
func TestExtractAlwaysEndsWithNewline(t *testing.T) {
	got, err := Extract("--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.HasSuffix(got, "\n") {
		t.Fatalf("expected trailing newline, got %q", got)
	}
}
