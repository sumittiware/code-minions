package agentlog

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// maxLogEntries bounds how many records are returned per stream.
const maxLogEntries = 2000

// Streams are the JSONL files a run writes.
var Streams = []string{
	"agent_logs.jsonl",
	"patch_history.jsonl",
	"test_history.jsonl",
}

// Read loads a run's log streams from its workspace.
//
// A stream that does not exist is returned as an empty list rather than an error:
// a run that failed early legitimately has no patch or test history, and that is
// itself useful information.
func Read(workspace string) (map[string][]map[string]any, error) {
	if workspace == "" {
		return nil, fmt.Errorf("agentlog: empty workspace path")
	}

	out := make(map[string][]map[string]any, len(Streams))

	for _, name := range Streams {
		entries, err := readStream(filepath.Join(workspace, name))
		if err != nil {
			return nil, err
		}

		out[name] = entries
	}

	return out, nil
}

func readStream(path string) ([]map[string]any, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []map[string]any{}, nil
		}
		return nil, fmt.Errorf("agentlog: open %s: %w", path, err)
	}
	defer f.Close()

	entries := []map[string]any{}

	scanner := bufio.NewScanner(f)

	// Patch entries embed a full diff, which can exceed the default token size.
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var entry map[string]any
		if err := json.Unmarshal(line, &entry); err != nil {
			// Skip a corrupt line rather than failing the whole read; the log is
			// append-only and a truncated final write is plausible.
			continue
		}

		entries = append(entries, entry)

		if len(entries) >= maxLogEntries {
			break
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("agentlog: read %s: %w", path, err)
	}

	return entries, nil
}
