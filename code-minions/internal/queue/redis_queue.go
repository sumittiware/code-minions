package queue

import (
	"context"
	"encoding/json"

	"github.com/redis/go-redis/v9"
	"github.com/sumittiware/code-minions/internal/domain"
)

// TaskQueue enqueues and dequeues tasks for workers.
type TaskQueue interface {
	Enqueue(ctx context.Context, task *domain.Task) error
	Dequeue(ctx context.Context) (*domain.Task, error)
}

type RedisQueue struct {
	client *redis.Client
	key    string
}

func NewRedisQueue(addr string) *RedisQueue {

	rdb := redis.NewClient(&redis.Options{
		Addr: addr,
	})

	return &RedisQueue{
		client: rdb,
		key:    "agent:tasks",
	}
}

func (q *RedisQueue) Enqueue(
	ctx context.Context,
	task *domain.Task,
) error {

	b, err := json.Marshal(task)
	if err != nil {
		return err
	}

	return q.client.LPush(
		ctx,
		q.key,
		b,
	).Err()
}

func (q *RedisQueue) Dequeue(
	ctx context.Context,
) (*domain.Task, error) {

	res, err := q.client.BRPop(
		ctx,
		0,
		q.key,
	).Result()

	if err != nil {
		return nil, err
	}

	var task domain.Task

	err = json.Unmarshal([]byte(res[1]), &task)

	return &task, err
}
