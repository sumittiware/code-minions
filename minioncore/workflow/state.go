package workflow

import "fmt"

type State struct {
	TaskID string

	Status string

	CurrentNode string

	RetryCount int

	MaxRetries int

	Context map[string]interface{}
}

// NewState returns a State with an initialized Context map.
//
// Use this rather than a bare literal: nodes read and write Context throughout a
// run, and a nil map panics on first write.
func NewState(taskID string, maxRetries int) *State {
	return &State{
		TaskID:     taskID,
		Status:     "PENDING",
		MaxRetries: maxRetries,
		Context:    map[string]interface{}{},
	}
}

// Set stores a value in the state context, initializing the map if needed.
func (s *State) Set(key string, value interface{}) {
	if s.Context == nil {
		s.Context = map[string]interface{}{}
	}
	s.Context[key] = value
}

// String returns a context value as a string, or "" if absent or another type.
//
// Context is an untyped bag written by many nodes, so reads go through these
// accessors instead of a bare type assertion: `s.Context[k].(string)` panics on a
// missing key, and a panic inside a worker goroutine takes down the process.
func (s *State) String(key string) string {
	v, ok := s.Context[key]
	if !ok || v == nil {
		return ""
	}

	str, ok := v.(string)
	if !ok {
		return ""
	}

	return str
}

// RequireString returns a context value as a non-empty string, or an error.
func (s *State) RequireString(key string) (string, error) {
	v, ok := s.Context[key]
	if !ok || v == nil {
		return "", fmt.Errorf("state context missing %q", key)
	}

	str, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("state context %q must be a string, got %T", key, v)
	}

	if str == "" {
		return "", fmt.Errorf("state context %q is empty", key)
	}

	return str, nil
}

// Int returns a context value as an int, or 0 if absent or another type.
//
// Used for loop counters a node owns itself, where RetryCount is already taken by
// a different loop in the same run.
func (s *State) Int(key string) int {
	v, ok := s.Context[key]
	if !ok || v == nil {
		return 0
	}

	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		// JSON-decoded numbers arrive as float64.
		return int(n)
	default:
		return 0
	}
}

// Strings returns a context value as a string slice, or nil if absent or another
// type.
func (s *State) Strings(key string) []string {
	v, ok := s.Context[key]
	if !ok || v == nil {
		return nil
	}

	out, ok := v.([]string)
	if !ok {
		return nil
	}

	return out
}

// AppendStrings adds values to a string-slice context key, skipping duplicates.
func (s *State) AppendStrings(key string, values ...string) {
	existing := s.Strings(key)

	seen := make(map[string]bool, len(existing))
	for _, e := range existing {
		seen[e] = true
	}

	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		existing = append(existing, v)
	}

	s.Set(key, existing)
}

// Bool returns a context value as a bool, or false if absent or another type.
func (s *State) Bool(key string) bool {
	v, ok := s.Context[key]
	if !ok || v == nil {
		return false
	}

	b, ok := v.(bool)
	if !ok {
		return false
	}

	return b
}
