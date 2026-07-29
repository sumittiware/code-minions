package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/sumittiware/code-minions/internal/domain"

	// Pure-Go SQLite driver: no cgo, so the service still builds as a static
	// binary and cross-compiles.
	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS tasks (
	id                TEXT PRIMARY KEY,
	repo              TEXT NOT NULL,
	branch            TEXT NOT NULL,
	request           TEXT NOT NULL,
	status            TEXT NOT NULL,
	current_node      TEXT NOT NULL DEFAULT '',
	work_branch       TEXT NOT NULL DEFAULT '',
	pr_url            TEXT NOT NULL DEFAULT '',
	error             TEXT NOT NULL DEFAULT '',
	workspace_path    TEXT NOT NULL DEFAULT '',
	repair_iterations INTEGER NOT NULL DEFAULT 0,
	created_at        TIMESTAMP NOT NULL,
	updated_at        TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_tasks_created_at ON tasks(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status);
`

// SQLiteStore is a durable TaskStore backed by a local SQLite file.
type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore opens (creating if needed) the database at path.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if path == "" {
		return nil, fmt.Errorf("sqlite: empty database path")
	}

	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("sqlite: create data directory: %w", err)
		}
	}

	// WAL keeps readers from blocking the worker's writes; busy_timeout absorbs
	// brief contention between concurrent workers instead of failing the write.
	dsn := fmt.Sprintf(
		"file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)",
		path,
	)

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open: %w", err)
	}

	// SQLite handles a single writer; keeping one connection avoids
	// SQLITE_BUSY under concurrent workers.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("sqlite: ping: %w", err)
	}

	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("sqlite: migrate: %w", err)
	}

	return &SQLiteStore{db: db}, nil
}

func (s *SQLiteStore) Save(ctx context.Context, task *domain.Task) error {
	const q = `
INSERT INTO tasks (
	id, repo, branch, request, status, current_node, work_branch,
	pr_url, error, workspace_path, repair_iterations, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	repo              = excluded.repo,
	branch            = excluded.branch,
	request           = excluded.request,
	status            = excluded.status,
	current_node      = excluded.current_node,
	work_branch       = excluded.work_branch,
	pr_url            = excluded.pr_url,
	error             = excluded.error,
	workspace_path    = excluded.workspace_path,
	repair_iterations = excluded.repair_iterations,
	updated_at        = excluded.updated_at
`

	_, err := s.db.ExecContext(ctx, q,
		task.ID,
		task.Repo,
		task.Branch,
		task.Request,
		string(task.Status),
		task.CurrentNode,
		task.WorkBranch,
		task.PRURL,
		task.Error,
		task.WorkspacePath,
		task.RepairIterations,
		task.CreatedAt,
		task.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("sqlite: save task %s: %w", task.ID, err)
	}

	return nil
}

func (s *SQLiteStore) Get(ctx context.Context, id string) (*domain.Task, error) {
	const q = `
SELECT id, repo, branch, request, status, current_node, work_branch,
       pr_url, error, workspace_path, repair_iterations, created_at, updated_at
FROM tasks WHERE id = ?
`

	task, err := scanTask(s.db.QueryRowContext(ctx, q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("sqlite: get task %s: %w", id, err)
	}

	return task, nil
}

func (s *SQLiteStore) List(ctx context.Context, limit int) ([]*domain.Task, error) {
	if limit <= 0 {
		limit = 50
	}

	const q = `
SELECT id, repo, branch, request, status, current_node, work_branch,
       pr_url, error, workspace_path, repair_iterations, created_at, updated_at
FROM tasks ORDER BY created_at DESC LIMIT ?
`

	rows, err := s.db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list tasks: %w", err)
	}
	defer rows.Close()

	var out []*domain.Task

	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("sqlite: list tasks: %w", err)
		}
		out = append(out, task)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: list tasks: %w", err)
	}

	return out, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

// rowScanner covers both *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanTask(row rowScanner) (*domain.Task, error) {
	var (
		task   domain.Task
		status string
	)

	err := row.Scan(
		&task.ID,
		&task.Repo,
		&task.Branch,
		&task.Request,
		&status,
		&task.CurrentNode,
		&task.WorkBranch,
		&task.PRURL,
		&task.Error,
		&task.WorkspacePath,
		&task.RepairIterations,
		&task.CreatedAt,
		&task.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	task.Status = domain.TaskStatus(status)

	return &task, nil
}
