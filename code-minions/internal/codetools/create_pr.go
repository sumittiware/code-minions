package codetools

import (
	"context"
	"fmt"

	"github.com/sumittiware/code-minions/internal/github"
	"github.com/sumittiware/minioncore/tools"
)

// CreatePRTool opens a pull request for the branch the agent pushed.
//
// The pull request is opened for human review and is never merged by this
// service.
type CreatePRTool struct {
	Client *github.Client
}

func (t *CreatePRTool) Name() string {
	return "create_pr"
}

func (t *CreatePRTool) RequiredCapability() tools.Capability {
	return tools.CapCreatePR
}

func (t *CreatePRTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	if t.Client == nil {
		return nil, fmt.Errorf("create_pr: github client not configured")
	}

	repoURL, err := stringInput(input, "repo")
	if err != nil {
		return nil, err
	}

	head, err := stringInput(input, "head")
	if err != nil {
		return nil, err
	}

	base, err := stringInput(input, "base")
	if err != nil {
		return nil, err
	}

	title, err := stringInput(input, "title")
	if err != nil {
		return nil, err
	}

	body := optStringInput(input, "body", "")

	repo, err := github.ParseRepoURL(repoURL)
	if err != nil {
		return nil, err
	}

	pr, err := t.Client.CreatePR(ctx, github.PullRequestInput{
		Repo:  repo,
		Head:  head,
		Base:  base,
		Title: title,
		Body:  body,
	})
	if err != nil {
		return nil, err
	}

	return tools.ToolOutput{
		"url":    pr.HTMLURL,
		"number": pr.Number,
	}, nil
}
