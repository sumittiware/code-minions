package queue

import (
	"context"

	"github.com/sumittiware/code-minions/internal/domain"
)

// MemoryQueue is an in-memory TaskQueue for tests or single-process use.
type MemoryQueue struct {
	ch chan *domain.Task
}

// NewMemoryQueue creates an in-memory queue with the given buffer size.
func NewMemoryQueue(size int) *MemoryQueue {
	return &MemoryQueue{
		ch: make(chan *domain.Task, size),
	}
}

func (q *MemoryQueue) Enqueue(ctx context.Context, task *domain.Task) error {
	select {
	case q.ch <- task:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (q *MemoryQueue) Dequeue(ctx context.Context) (*domain.Task, error) {
	select {
	case task := <-q.ch:
		return task, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
