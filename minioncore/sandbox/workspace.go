package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
)

// repoDir is the subdirectory a task's repository is checked out into.
const repoDir = "repo"

// Workspace is one task's isolated directory on disk.
//
// The repository is checked out into a subdirectory rather than the workspace
// root so that metadata (agent logs, patch history) can live alongside it: git
// clone refuses a non-empty destination, and the logs are created before the
// clone runs.
type Workspace struct {
	TaskID string
	Path   string
}

// RepoPath is the checkout directory, and the working directory for every command
// that operates on repository code.
func (w *Workspace) RepoPath() string {
	return filepath.Join(w.Path, repoDir)
}

type Manager struct {
	BaseDir string
}

func NewManager(baseDir string) *Manager {
	return &Manager{
		BaseDir: baseDir,
	}
}

func (m *Manager) Create(taskID string) (*Workspace, error) {
	if taskID == "" {
		return nil, fmt.Errorf("workspace: empty task id")
	}

	// Guard against a task id escaping the base directory via path separators.
	if filepath.Base(taskID) != taskID || taskID == "." || taskID == ".." {
		return nil, fmt.Errorf("workspace: invalid task id %q", taskID)
	}

	path := filepath.Join(m.BaseDir, taskID)

	if err := os.MkdirAll(path, 0o755); err != nil {
		return nil, err
	}

	return &Workspace{
		TaskID: taskID,
		Path:   path,
	}, nil
}

func (m *Manager) Destroy(ws *Workspace) error {
	if ws == nil || ws.Path == "" {
		return nil
	}
	return os.RemoveAll(ws.Path)
}
