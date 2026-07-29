package codetools

import (
	"context"
	"time"

	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
)

const (
	defaultSearchTimeout  = 30 * time.Second
	maxSearchResultLines  = 100
	grepExitCodeNoMatches = 1
)

// SearchCodeTool greps the workspace for a query string.
type SearchCodeTool struct {
	Runner  sandbox.Runner
	Timeout time.Duration
}

func (t *SearchCodeTool) Name() string {
	return "search_code"
}

func (t *SearchCodeTool) RequiredCapability() tools.Capability {
	return tools.CapReadFile
}

func (t *SearchCodeTool) Execute(
	ctx context.Context,
	input tools.ToolInput,
) (tools.ToolOutput, error) {

	workspace, err := stringInput(input, "workspace")
	if err != nil {
		return nil, err
	}

	query, err := stringInput(input, "query")
	if err != nil {
		return nil, err
	}

	timeout := t.Timeout
	if timeout <= 0 {
		timeout = defaultSearchTimeout
	}

	res, err := t.Runner.Exec(ctx, sandbox.ExecRequest{
		Workspace: workspace,
		// -F: treat the query literally. It originates from model output, and an
		// unescaped regex would otherwise be a syntax error or a pathological match.
		Argv:    []string{"grep", "-R", "-n", "-F", "--exclude-dir=.git", "--", query, "."},
		Network: false,
		Timeout: timeout,
	})
	if err != nil {
		return nil, err
	}

	// grep exits 1 when nothing matched. That is an empty result, not a failure;
	// treating it as an error fails the whole node whenever a search misses.
	if res.ExitCode == grepExitCodeNoMatches {
		return tools.ToolOutput{
			"results": "",
			"matched": false,
		}, nil
	}

	if !res.Success() {
		return nil, &toolError{
			tool:   t.Name(),
			code:   res.ExitCode,
			output: truncateTail(res.Output, 20),
		}
	}

	return tools.ToolOutput{
		"results": truncateHead(res.Output, maxSearchResultLines),
		"matched": true,
	}, nil
}
