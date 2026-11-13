package workflow

import (
	"context"
)

type ServiceE interface {
	Chain(ctx context.Context) (float64, error)
	Random(ctx context.Context) (float64, error)
}

type ServiceEImpl struct{}

func NewServiceEImpl(ctx context.Context) (ServiceE, error) {
	return &ServiceEImpl{}, nil
}

func (s *ServiceEImpl) Chain(ctx context.Context) (float64, error) {
	return work(2), nil
}

func (s *ServiceEImpl) Random(ctx context.Context) (float64, error) {
	return work(200), nil
}
