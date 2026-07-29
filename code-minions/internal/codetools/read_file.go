package codetools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sumittiware/minioncore/tools"
)

// maxReadFileBytes bounds how much of a single file enters an LLM prompt.
const maxReadFileBytes = 64 * 1024

// ReadFileTool reads one file from the task workspace.
type ReadFileTool struct{}

func (t *ReadFileTool) Name() string {
	return "read_file"
}

func (t *ReadFileTool) RequiredCapability() tools.Capability {
	return tools.CapReadFile
}

func (t *ReadFileTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	workspace, err := stringInput(input, "workspace")
	if err != nil {
		return nil, err
	}

	rel, err := stringInput(input, "path")
	if err != nil {
		return nil, err
	}

	// The path comes from search results derived from model output, so it is
	// confined to the workspace before opening.
	if err := checkWithinWorkspace(workspace, rel); err != nil {
		return nil, err
	}

	target := filepath.Join(workspace, rel)

	info, err := os.Stat(target)
	if err != nil {
		return nil, fmt.Errorf("read_file %s: %w", rel, err)
	}

	if info.IsDir() {
		return nil, fmt.Errorf("read_file %s: is a directory", rel)
	}

	data, err := os.ReadFile(target)
	if err != nil {
		return nil, fmt.Errorf("read_file %s: %w", rel, err)
	}

	truncated := false
	if len(data) > maxReadFileBytes {
		data = data[:maxReadFileBytes]
		truncated = true
	}

	return tools.ToolOutput{
		"content":   string(data),
		"path":      rel,
		"truncated": truncated,
	}, nil
}
