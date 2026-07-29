package domain

import "time"

type TaskStatus string

const (
	StatusPending   TaskStatus = "PENDING"
	StatusRunning   TaskStatus = "RUNNING"
	StatusCompleted TaskStatus = "COMPLETED"
	StatusFailed    TaskStatus = "FAILED"
)

// Terminal reports whether the status is final.
func (s TaskStatus) Terminal() bool {
	return s == StatusCompleted || s == StatusFailed
}

type Task struct {
	ID      string `json:"id"`
	Repo    string `json:"repo"`
	Branch  string `json:"branch"`
	Request string `json:"request"`

	Status TaskStatus `json:"status"`

	// CurrentNode is the workflow node last entered, so an in-flight task's
	// progress is visible without reading the log files.
	CurrentNode string `json:"current_node,omitempty"`

	// WorkBranch is the branch the agent commits and pushes to.
	WorkBranch string `json:"work_branch,omitempty"`

	// PRURL is the pull request opened on success.
	PRURL string `json:"pr_url,omitempty"`

	// Error explains a FAILED task.
	Error string `json:"error,omitempty"`

	// WorkspacePath locates the run's logs and patch history on disk.
	WorkspacePath string `json:"workspace_path,omitempty"`

	// RepairIterations counts how many repair attempts the run used.
	RepairIterations int `json:"repair_iterations,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
