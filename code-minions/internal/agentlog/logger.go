package agentlog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/sumittiware/minioncore/patchanalyzer"
)

type Logger struct {
	workspace string
}

func NewLogger(workspace string) *Logger {
	return &Logger{workspace: workspace}
}

func (l *Logger) Log(node string, message string) error {

	entry := map[string]interface{}{
		"timestamp": time.Now().UTC(),
		"node":      node,
		"message":   message,
	}

	return l.append("agent_logs.jsonl", entry)
}

func (l *Logger) Patch(iteration int, patch string) error {

	stats := patchanalyzer.Analyze(patch)

	entry := map[string]interface{}{
		"timestamp":      time.Now().UTC(),
		"iteration":      iteration,
		"files_modified": stats.FilesModified,
		"lines_added":    stats.LinesAdded,
		"lines_removed":  stats.LinesRemoved,
		"patch":          patch,
	}

	return l.append("patch_history.jsonl", entry)
}

func (l *Logger) Test(iteration int, success bool, output string) error {

	entry := map[string]interface{}{
		"timestamp": time.Now().UTC(),
		"iteration": iteration,
		"success":   success,
		"output":    output,
	}

	return l.append("test_history.jsonl", entry)
}

func (l *Logger) append(file string, data interface{}) error {

	path := filepath.Join(l.workspace, file)

	f, err := os.OpenFile(
		path,
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		0644,
	)
	if err != nil {
		return err
	}
	defer f.Close()

	b, err := json.Marshal(data)
	if err != nil {
		return err
	}

	_, err = f.Write(append(b, '\n'))
	return err
}
