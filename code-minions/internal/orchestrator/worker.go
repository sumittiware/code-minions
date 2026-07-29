package orchestrator

import (
	"context"
	"fmt"
	"log"
	"runtime/debug"
	"time"

	"github.com/sumittiware/code-minions/internal/domain"
	"github.com/sumittiware/code-minions/internal/execution"
	"github.com/sumittiware/minioncore/workflow"
)

// StartWorkers launches n workers consuming the task queue.
func (o *Orchestrator) StartWorkers(ctx context.Context, n int) {
	if n <= 0 {
		n = 1
	}

	for i := 0; i < n; i++ {
		go o.worker(ctx, i)
	}
}

func (o *Orchestrator) worker(ctx context.Context, id int) {
	log.Printf("worker %d started", id)

	for {
		if ctx.Err() != nil {
			log.Printf("worker %d stopping: %v", id, ctx.Err())
			return
		}

		task, err := o.queue.Dequeue(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}

			// Back off so a persistently failing queue does not spin a hot loop.
			log.Printf("worker %d dequeue error: %v", id, err)
			time.Sleep(time.Second)
			continue
		}

		if task == nil {
			continue
		}

		log.Printf("worker %d picked task %s", id, task.ID)
		o.runTask(ctx, task.ID)
	}
}

// runTask executes one task and records its outcome.
//
// A panic is recovered here rather than allowed to propagate: a worker runs in its
// own goroutine, so an unrecovered panic in any node would take down the whole
// server along with every other in-flight task.
func (o *Orchestrator) runTask(ctx context.Context, taskID string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("task %s panicked: %v\n%s", taskID, r, debug.Stack())
			o.finish(ctx, taskID, nil, fmt.Errorf("internal error: %v", r))
		}
	}()

	task, err := o.store.Get(ctx, taskID)
	if err != nil {
		log.Printf("task %s: load failed: %v", taskID, err)
		return
	}

	task.Status = domain.StatusRunning
	task.UpdatedAt = time.Now().UTC()
	if err := o.store.Save(ctx, task); err != nil {
		log.Printf("task %s: could not mark running: %v", taskID, err)
	}

	state, execCtx := o.prepare(task)

	engine, err := workflow.BuildEngine(o.runtime.Workflow, o.runtime.NodeRegistry)
	if err != nil {
		o.finish(ctx, taskID, state, fmt.Errorf("build workflow: %w", err))
		return
	}

	engine.Use(workflow.LoggingMiddleware())
	engine.Use(o.progressMiddleware(taskID))
	engine.Use(workflow.RetryMiddleware(
		o.runtime.NodeRetries, o.runtime.RetrySkip...,
	))

	runErr := engine.Run(execCtx.WithContext(ctx), state)

	o.finish(ctx, taskID, state, runErr)
	o.cleanupWorkspace(execCtx, runErr)
}

// prepare builds the workflow state and execution context for a task.
//
// The state context is seeded with every key the nodes read. Nodes look these up by
// name, so a missing key is a run-time failure rather than a compile error.
func (o *Orchestrator) prepare(
	task *domain.Task,
) (*workflow.State, *execution.ExecutionContext) {

	state := workflow.NewState(task.ID, o.runtime.MaxRepairIterations)
	state.Status = string(domain.StatusRunning)

	baseBranch := task.Branch
	if baseBranch == "" {
		baseBranch = "main"
	}

	workBranch := task.WorkBranch
	if workBranch == "" {
		workBranch = o.workBranch(task.ID)
	}

	state.Set("repo", task.Repo)
	state.Set("base_branch", baseBranch)
	state.Set("work_branch", workBranch)
	state.Set("task", task.Request)
	state.Set("bug_hint", "")
	state.Set("test_output", "")

	execCtx := &execution.ExecutionContext{
		Tools: o.runtime.Tools,
		LLM:   o.runtime.LLM,
	}

	if o.runtime.GitToken != "" {
		execCtx.Git = &execution.GitCredentials{Token: o.runtime.GitToken}
	}

	// The workspace and logger are created by the setup_workspace node, so a
	// failure there is an ordinary node failure with a recorded reason.
	return state, execCtx
}

// progressMiddleware records which node a task is in, so an in-flight run's
// progress is visible through the API.
func (o *Orchestrator) progressMiddleware(taskID string) workflow.Middleware {
	return func(next workflow.NodeRunner) workflow.NodeRunner {
		return func(
			ctx context.Context,
			state *workflow.State,
			node workflow.Node,
		) error {
			if task, err := o.store.Get(ctx, taskID); err == nil {
				task.CurrentNode = node.Name()
				task.RepairIterations = state.RetryCount
				task.UpdatedAt = time.Now().UTC()

				if err := o.store.Save(ctx, task); err != nil {
					log.Printf("task %s: progress not saved: %v", taskID, err)
				}
			}

			return next(ctx, state, node)
		}
	}
}

// finish records the terminal status of a run.
func (o *Orchestrator) finish(
	ctx context.Context,
	taskID string,
	state *workflow.State,
	runErr error,
) {
	task, err := o.store.Get(ctx, taskID)
	if err != nil {
		log.Printf("task %s: could not load to finalize: %v", taskID, err)
		return
	}

	if state != nil {
		task.RepairIterations = state.RetryCount

		if ws := state.String("workspace"); ws != "" {
			task.WorkspacePath = ws
		}
		if url := state.String("pr_url"); url != "" {
			task.PRURL = url
		}
	}

	if runErr != nil {
		task.Status = domain.StatusFailed
		task.Error = runErr.Error()
		log.Printf("task %s failed: %v", taskID, runErr)
	} else {
		task.Status = domain.StatusCompleted
		task.Error = ""
		log.Printf("task %s completed: %s", taskID, task.PRURL)
	}

	task.UpdatedAt = time.Now().UTC()

	if err := o.store.Save(ctx, task); err != nil {
		log.Printf("task %s: could not save final status: %v", taskID, err)
	}
}

// cleanupWorkspace removes a successful run's workspace, and keeps a failed one
// when configured: its logs and partial tree are the only record of what happened.
func (o *Orchestrator) cleanupWorkspace(
	execCtx *execution.ExecutionContext,
	runErr error,
) {
	if execCtx == nil || execCtx.Workspace == nil || o.runtime.Sandbox == nil {
		return
	}

	if runErr != nil && o.runtime.RetainFailedWorkspaces {
		log.Printf(
			"task %s: retaining workspace %s for debugging",
			execCtx.Workspace.TaskID, execCtx.Workspace.Path,
		)
		return
	}

	if err := o.runtime.Sandbox.Destroy(execCtx.Workspace); err != nil {
		log.Printf("workspace cleanup failed: %v", err)
	}
}
