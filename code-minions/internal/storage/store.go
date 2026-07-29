// Package storage persists tasks.
package storage

import (
	"context"
	"errors"

	"github.com/sumittiware/code-minions/internal/domain"
)

// ErrNotFound is returned when a task does not exist.
var ErrNotFound = errors.New("task not found")

// TaskStore persists tasks and their progress.
//
// Progress is written back as a run advances, so a task's status survives a
// restart and a reviewer can see where a run stopped.
type TaskStore interface {
	Save(ctx context.Context, task *domain.Task) error
	Get(ctx context.Context, id string) (*domain.Task, error)
	List(ctx context.Context, limit int) ([]*domain.Task, error)
	Close() error
}
