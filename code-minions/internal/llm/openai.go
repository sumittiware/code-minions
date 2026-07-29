package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

const (
	defaultOpenAIBase = "https://api.openai.com/v1"

	// A patch-generation call over a large prompt can be slow, but it must not be
	// unbounded: an in-flight request holds a worker.
	defaultRequestTimeout = 4 * time.Minute

	maxAttempts     = 3
	retryBaseDelay  = 2 * time.Second
	maxErrorBodyLen = 2 * 1024
)

// OpenAI implements minioncore/llm.Client using OpenAI Chat Completions.
type OpenAI struct {
	APIKey string
	Model  string
	Base   string // optional; defaults to https://api.openai.com/v1

	HTTP *http.Client
}

// NewOpenAI returns an OpenAI client. APIKey may be empty to use OPENAI_API_KEY.
func NewOpenAI(apiKey, model string) *OpenAI {
	if apiKey == "" {
		apiKey = os.Getenv("OPENAI_API_KEY")
	}
	if model == "" {
		model = "gpt-4o-mini"
	}

	return &OpenAI{
		APIKey: apiKey,
		Model:  model,
		Base:   defaultOpenAIBase,
		HTTP:   &http.Client{Timeout: defaultRequestTimeout},
	}
}

// Complete sends the prompt as a user message and returns the assistant reply.
//
// Transient failures (rate limits, 5xx) are retried with backoff: a task that has
// already cloned a repository and built context should not be abandoned because of
// a momentary API hiccup.
func (c *OpenAI) Complete(ctx context.Context, prompt string) (string, error) {
	if c.APIKey == "" {
		return "", fmt.Errorf("llm: OPENAI_API_KEY not set")
	}

	body := chatRequest{
		Model: c.Model,
		Messages: []chatMessage{
			{Role: "user", Content: prompt},
		},
	}

	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}

	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		content, retryable, err := c.attempt(ctx, raw)
		if err == nil {
			return content, nil
		}

		lastErr = err

		if !retryable || attempt == maxAttempts {
			break
		}

		delay := retryBaseDelay * time.Duration(attempt)

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(delay):
		}
	}

	return "", lastErr
}

// attempt performs one request, reporting whether the failure is worth retrying.
func (c *OpenAI) attempt(
	ctx context.Context,
	raw []byte,
) (content string, retryable bool, err error) {

	base := c.Base
	if base == "" {
		base = defaultOpenAIBase
	}

	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(raw),
	)
	if err != nil {
		return "", false, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		// Transport errors are usually transient.
		return "", true, fmt.Errorf("llm: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyLen))

		retry := resp.StatusCode == http.StatusTooManyRequests ||
			resp.StatusCode >= http.StatusInternalServerError

		return "", retry, fmt.Errorf(
			"llm: OpenAI API %s: %s", resp.Status, bytes.TrimSpace(detail),
		)
	}

	var out chatResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", false, err
	}

	if len(out.Choices) == 0 {
		return "", false, fmt.Errorf("llm: no choices in response")
	}

	return out.Choices[0].Message.Content, false, nil
}

func (c *OpenAI) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: defaultRequestTimeout}
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
}
