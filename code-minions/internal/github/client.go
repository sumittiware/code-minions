package github

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultBaseURL = "https://api.github.com"
	apiVersion     = "2022-11-28"
	requestTimeout = 30 * time.Second
	maxErrorBody   = 4 * 1024
)

// Client talks to the GitHub REST API.
//
// This is a hand-rolled client over net/http rather than a vendored SDK: the
// service needs exactly one endpoint, and the project deliberately keeps its
// dependency surface small.
type Client struct {
	Token   string
	BaseURL string
	HTTP    *http.Client
}

// NewClient returns a Client authenticating with token.
func NewClient(token string) *Client {
	return &Client{
		Token:   token,
		BaseURL: defaultBaseURL,
		HTTP:    &http.Client{Timeout: requestTimeout},
	}
}

// PullRequestInput describes a pull request to open.
type PullRequestInput struct {
	Repo  Repo
	Head  string // branch containing the changes
	Base  string // branch to merge into
	Title string
	Body  string
}

// PullRequest is the created pull request.
type PullRequest struct {
	Number  int    `json:"number"`
	HTMLURL string `json:"html_url"`
	State   string `json:"state"`
}

// CreatePR opens a pull request.
//
// The pull request is opened as a normal reviewable PR and is never merged by
// this service: a human reviewing agent-authored code is the safety gate.
func (c *Client) CreatePR(
	ctx context.Context,
	in PullRequestInput,
) (PullRequest, error) {

	if c.Token == "" {
		return PullRequest{}, fmt.Errorf("github: no token configured")
	}

	if in.Head == "" || in.Base == "" {
		return PullRequest{}, fmt.Errorf("github: head and base branches are required")
	}

	if in.Title == "" {
		return PullRequest{}, fmt.Errorf("github: pull request title is required")
	}

	payload := map[string]any{
		"title": in.Title,
		"body":  in.Body,
		"head":  in.Head,
		"base":  in.Base,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return PullRequest{}, fmt.Errorf("github: encode request: %w", err)
	}

	endpoint := fmt.Sprintf(
		"%s/repos/%s/%s/pulls",
		strings.TrimSuffix(c.baseURL(), "/"),
		in.Repo.Owner,
		in.Repo.Name,
	)

	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, endpoint, bytes.NewReader(body),
	)
	if err != nil {
		return PullRequest{}, fmt.Errorf("github: build request: %w", err)
	}

	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return PullRequest{}, fmt.Errorf("github: create pull request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return PullRequest{}, fmt.Errorf(
			"github: create pull request: %s: %s",
			resp.Status, strings.TrimSpace(string(detail)),
		)
	}

	var pr PullRequest
	if err := json.NewDecoder(resp.Body).Decode(&pr); err != nil {
		return PullRequest{}, fmt.Errorf("github: decode response: %w", err)
	}

	return pr, nil
}

func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	return defaultBaseURL
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: requestTimeout}
}
