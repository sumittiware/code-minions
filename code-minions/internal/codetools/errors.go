package codetools

import "fmt"

// toolError reports a command that ran but exited non-zero in a way the tool
// treats as a failure.
type toolError struct {
	tool   string
	code   int
	output string
}

func (e *toolError) Error() string {
	return fmt.Sprintf("%s failed (exit %d): %s", e.tool, e.code, e.output)
}
