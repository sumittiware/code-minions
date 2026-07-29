package orchestrator

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sumittiware/code-minions/internal/config"
	"github.com/sumittiware/code-minions/internal/domain"
	"github.com/sumittiware/code-minions/internal/github"
	"github.com/sumittiware/code-minions/internal/queue"
	"github.com/sumittiware/code-minions/internal/storage"
	"github.com/sumittiware/minioncore/llm"
	"github.com/sumittiware/minioncore/sandbox"
	"github.com/sumittiware/minioncore/tools"
	"github.com/sumittiware/minioncore/workflow"
)

// Runtime holds the process-wide dependencies a task run needs.
//
// These are built once at startup rather than per task: the tool registry, policy,
// and runners are immutable, and rebuilding them per task was both wasteful and a
// source of drift between what a node calls and what the policy permits.
type Runtime struct {
	// Tools resolves and capability-checks every tool call.
	Tools *tools.Executor

	// NodeRegistry constructs workflow nodes by id.
	NodeRegistry *workflow.Registry

	// Workflow is the validated graph definition.
	Workflow *workflow.WorkflowConfig

	// Sandbox creates per-task workspaces.
	Sandbox *sandbox.Manager

	// LLM serves the agentic nodes.
	LLM llm.Client

	// GitToken authenticates clone and push.
	GitToken string

	// NodeRetries is the transient retry count; RetrySkip lists nodes exempt
	// from it because their failure is a verification result.
	NodeRetries int
	RetrySkip   []string

	// MaxRepairIterations bounds the repair loop.
	MaxRepairIterations int

	// RetainFailedWorkspaces keeps a failed run's workspace for debugging.
	RetainFailedWorkspaces bool
}

// Orchestrator creates tasks and runs them through the workflow.
type Orchestrator struct {
	store   storage.TaskStore
	queue   queue.TaskQueue
	config  *config.Config
	runtime *Runtime
}

func New(
	store storage.TaskStore,
	q queue.TaskQueue,
	cfg *config.Config,
	runtime *Runtime,
) *Orchestrator {
	return &Orchestrator{
		store:   store,
		queue:   q,
		config:  cfg,
		runtime: runtime,
	}
}

// ErrRepoNotAllowed is returned when a task targets a repository outside the
// configured allowlist.
var ErrRepoNotAllowed = fmt.Errorf("repository not permitted")

// CreateTask validates a request, persists it, and enqueues it.
func (o *Orchestrator) CreateTask(
	ctx context.Context,
	repo, branch, request string,
) (*domain.Task, error) {

	repo = strings.TrimSpace(repo)
	request = strings.TrimSpace(request)

	if repo == "" {
		return nil, fmt.Errorf("repo is required")
	}
	if request == "" {
		return nil, fmt.Errorf("request is required")
	}

	// Verify the target before a credential is ever pointed at it.
	if _, err := github.ParseRepoURL(repo); err != nil {
		return nil, err
	}

	if o.config != nil && !o.config.Git.RepoAllowed(repo) {
		return nil, fmt.Errorf("%w: %s", ErrRepoNotAllowed, repo)
	}

	if branch == "" && o.config != nil {
		branch = o.config.Agent.DefaultBaseBranch
	}

	now := time.Now().UTC()
	id := uuid.NewString()

	task := &domain.Task{
		ID:         id,
		Repo:       repo,
		Branch:     branch,
		Request:    request,
		Status:     domain.StatusPending,
		WorkBranch: o.workBranch(id),
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	if err := o.store.Save(ctx, task); err != nil {
		return nil, err
	}

	if err := o.queue.Enqueue(ctx, task); err != nil {
		// The task is already persisted, so record why it will never run rather
		// than leaving it PENDING forever.
		task.Status = domain.StatusFailed
		task.Error = "enqueue failed: " + err.Error()
		task.UpdatedAt = time.Now().UTC()

		if saveErr := o.store.Save(ctx, task); saveErr != nil {
			log.Printf("task %s: enqueue failed and status not saved: %v", task.ID, saveErr)
		}

		return nil, err
	}

	return task, nil
}

// GetTask returns a task by id.
func (o *Orchestrator) GetTask(ctx context.Context, id string) (*domain.Task, error) {
	return o.store.Get(ctx, id)
}

// ListTasks returns the most recent tasks.
func (o *Orchestrator) ListTasks(ctx context.Context, limit int) ([]*domain.Task, error) {
	return o.store.List(ctx, limit)
}

// workBranch builds the branch name a task pushes to.
func (o *Orchestrator) workBranch(taskID string) string {
	prefix := "minion"
	if o.config != nil && o.config.Agent.BranchPrefix != "" {
		prefix = o.config.Agent.BranchPrefix
	}

	short := taskID
	if len(short) > 8 {
		short = short[:8]
	}

	return fmt.Sprintf("%s/%s", prefix, short)
}
