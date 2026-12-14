package goquex

import (
	"context"

	"github.com/pkg/errors"
	"github.com/qor5/go-que/supervisor"
)

type WorkerService struct {
	supervisor.WorkerController
	startFunc func(ctx context.Context) (supervisor.WorkerController, error)
	name      string
}

func NewWorkerService(startFunc func(ctx context.Context) (supervisor.WorkerController, error)) *WorkerService {
	return &WorkerService{
		startFunc: startFunc,
	}
}

func (q *WorkerService) Start(ctx context.Context) error {
	ctrl, err := q.startFunc(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to start worker controller")
	}
	q.WorkerController = ctrl
	return nil
}

func (q *WorkerService) WithName(name string) *WorkerService {
	q.name = name
	return q
}

func (q *WorkerService) GetName() string {
	return q.name
}
