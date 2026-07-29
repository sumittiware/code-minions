package codetools

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sumittiware/minioncore/tools"
)

// maxRepoMapLines bounds the directory listing placed in an LLM prompt.
const maxRepoMapLines = 400

type RepoMapTool struct{}

func (t *RepoMapTool) Name() string {
	return "repo_map"
}

func (t *RepoMapTool) RequiredCapability() tools.Capability {
	return tools.CapRepoMap
}

func (t *RepoMapTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	workspace, err := stringInput(input, "workspace")
	if err != nil {
		return nil, err
	}

	tree, err := buildRepoTree(workspace, 3)
	if err != nil {
		return nil, err
	}

	return tools.ToolOutput{
		"repo_map": truncateHead(tree, maxRepoMapLines),
	}, nil
}

func buildRepoTree(root string, maxDepth int) (string, error) {

	var builder strings.Builder

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {

		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(root, path)

		depth := strings.Count(rel, string(os.PathSeparator))

		if depth > maxDepth {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if strings.HasPrefix(rel, ".git") {
			return nil
		}

		indent := strings.Repeat("  ", depth)

		builder.WriteString(indent + d.Name() + "\n")

		return nil
	})

	return builder.String(), err
}
