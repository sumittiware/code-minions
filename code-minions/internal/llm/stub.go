package llm

import (
	"context"
	"errors"
)

// Stub implements minioncore/llm.Client for use when no real LLM is configured.
type Stub struct{}

func (s *Stub) Complete(ctx context.Context, prompt string) (string, error) {
	return "", errors.New("llm: no implementation configured")
}
