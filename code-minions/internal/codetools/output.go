package codetools

import (
	"fmt"
	"strings"
)

// truncateHead keeps the first maxLines lines.
func truncateHead(output string, maxLines int) string {
	lines := strings.Split(output, "\n")
	if len(lines) <= maxLines {
		return output
	}

	return strings.Join(lines[:maxLines], "\n") +
		fmt.Sprintf("\n... [%d more lines truncated]", len(lines)-maxLines)
}

// truncateTail keeps the last maxLines lines.
//
// Command output feeds straight into an LLM prompt, and for compiler and test
// output the actionable part is at the end, so the tail is what to preserve when
// trimming to fit.
func truncateTail(output string, maxLines int) string {
	lines := strings.Split(output, "\n")
	if len(lines) <= maxLines {
		return output
	}

	dropped := len(lines) - maxLines

	return fmt.Sprintf("... [%d earlier lines truncated]\n", dropped) +
		strings.Join(lines[dropped:], "\n")
}
