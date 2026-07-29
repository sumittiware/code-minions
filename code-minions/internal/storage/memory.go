package storage

import (
	"context"
	"sort"
	"sync"

	"github.com/sumittiware/code-minions/internal/domain"
)

// MemoryStore is a non-durable TaskStore for tests and local development.
type MemoryStore struct {
	mu    sync.RWMutex
	tasks map[string]*domain.Task
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		tasks: make(map[string]*domain.Task),
	}
}

func (m *MemoryStore) Save(_ context.Context, task *domain.Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Store a copy so later mutation by a worker cannot race with a reader.
	copied := *task
	m.tasks[task.ID] = &copied

	return nil
}

func (m *MemoryStore) Get(_ context.Context, id string) (*domain.Task, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	t, ok := m.tasks[id]
	if !ok {
		return nil, ErrNotFound
	}

	copied := *t
	return &copied, nil
}

func (m *MemoryStore) List(_ context.Context, limit int) ([]*domain.Task, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]*domain.Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		copied := *t
		out = append(out, &copied)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})

	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}

	return out, nil
}

func (m *MemoryStore) Close() error { return nil }
