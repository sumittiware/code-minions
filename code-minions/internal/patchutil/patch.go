// Package patchutil normalizes LLM output into a unified diff that git can apply.
package patchutil

import (
	"fmt"
	"strings"
)

// Extract pulls a unified diff out of raw LLM output.
//
// Models are asked to return only a patch but routinely wrap it in a markdown
// fence and/or prefix it with prose ("Here's the fix:"). Extract unwraps the
// fence when present and otherwise drops everything before the first diff
// header, so the result is safe to hand to `git apply`.
func Extract(raw string) (string, error) {
	patch := strings.TrimSpace(raw)
	if patch == "" {
		return "", fmt.Errorf("empty patch")
	}

	if fenced, ok := extractFenced(patch); ok {
		patch = fenced
	}

	patch = trimToDiffHeader(patch)
	if patch == "" {
		return "", fmt.Errorf("no unified diff found in model output")
	}

	// git apply requires a trailing newline on the final hunk line.
	if !strings.HasSuffix(patch, "\n") {
		patch += "\n"
	}

	return patch, nil
}

// extractFenced returns the contents of the first fenced block that looks like a
// diff, preferring a block explicitly tagged diff/patch.
func extractFenced(s string) (string, bool) {
	blocks := fencedBlocks(s)
	if len(blocks) == 0 {
		return "", false
	}

	for _, b := range blocks {
		if b.lang == "diff" || b.lang == "patch" {
			return b.body, true
		}
	}

	for _, b := range blocks {
		if hasDiffHeader(b.body) {
			return b.body, true
		}
	}

	return "", false
}

type fencedBlock struct {
	lang string
	body string
}

func fencedBlocks(s string) []fencedBlock {
	lines := strings.Split(s, "\n")

	var (
		blocks  []fencedBlock
		current []string
		lang    string
		inBlock bool
	)

	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			if inBlock {
				blocks = append(blocks, fencedBlock{
					lang: lang,
					body: strings.Join(current, "\n"),
				})
				current = nil
				lang = ""
				inBlock = false
				continue
			}

			lang = strings.ToLower(strings.TrimSpace(
				strings.TrimPrefix(strings.TrimSpace(line), "```"),
			))
			inBlock = true
			continue
		}

		if inBlock {
			current = append(current, line)
		}
	}

	// An unterminated fence still carries a usable body.
	if inBlock && len(current) > 0 {
		blocks = append(blocks, fencedBlock{
			lang: lang,
			body: strings.Join(current, "\n"),
		})
	}

	return blocks
}

// trimToDiffHeader drops any prose preceding the first diff header line.
func trimToDiffHeader(s string) string {
	lines := strings.Split(s, "\n")

	for i, line := range lines {
		if isDiffHeader(line) {
			return strings.TrimRight(strings.Join(lines[i:], "\n"), "\n")
		}
	}

	return ""
}

func hasDiffHeader(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		if isDiffHeader(line) {
			return true
		}
	}
	return false
}

func isDiffHeader(line string) bool {
	return strings.HasPrefix(line, "diff --git ") ||
		strings.HasPrefix(line, "--- ") ||
		strings.HasPrefix(line, "Index: ")
}
