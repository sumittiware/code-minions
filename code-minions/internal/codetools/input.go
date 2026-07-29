package codetools

import (
	"fmt"

	"github.com/sumittiware/minioncore/tools"
)

// stringInput reads a required string field from tool input.
//
// Tool input is an untyped map fed partly by LLM-driven nodes, so every read goes
// through a checked assertion: a bare input["k"].(string) panics on a missing or
// wrong-typed key, and a panic in a worker goroutine takes down the process.
func stringInput(input tools.ToolInput, key string) (string, error) {
	v, ok := input[key]
	if !ok || v == nil {
		return "", fmt.Errorf("missing required input %q", key)
	}

	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("input %q must be a string, got %T", key, v)
	}

	if s == "" {
		return "", fmt.Errorf("input %q must not be empty", key)
	}

	return s, nil
}

// optStringInput reads an optional string field, returning def when absent.
func optStringInput(input tools.ToolInput, key, def string) string {
	v, ok := input[key]
	if !ok || v == nil {
		return def
	}

	s, ok := v.(string)
	if !ok || s == "" {
		return def
	}

	return s
}
