package tools

import "context"

type ToolInput map[string]interface{}
type ToolOutput map[string]interface{}

// String returns an output value as a string, or "" if absent or another type.
//
// Tool output is untyped, so callers use these accessors rather than a bare type
// assertion, which panics on a missing or differently-typed key.
func (o ToolOutput) String(key string) string {
	v, ok := o[key]
	if !ok || v == nil {
		return ""
	}

	s, ok := v.(string)
	if !ok {
		return ""
	}

	return s
}

// Strings returns an output value as a string slice, or nil if absent or another
// type.
func (o ToolOutput) Strings(key string) []string {
	v, ok := o[key]
	if !ok || v == nil {
		return nil
	}

	out, ok := v.([]string)
	if !ok {
		return nil
	}

	return out
}

// Bool returns an output value as a bool, or false if absent or another type.
func (o ToolOutput) Bool(key string) bool {
	v, ok := o[key]
	if !ok || v == nil {
		return false
	}

	b, ok := v.(bool)
	if !ok {
		return false
	}

	return b
}

type Tool interface {
	Name() string
	RequiredCapability() Capability
	Execute(ctx context.Context, input ToolInput) (ToolOutput, error)
}
