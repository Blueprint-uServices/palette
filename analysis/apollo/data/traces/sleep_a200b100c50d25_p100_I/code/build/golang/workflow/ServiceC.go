package workflow

import (
	"context"
)

type ServiceC interface {
	NoDep(ctx context.Context) (float64, error)
}

type ServiceCImpl struct{}

func NewServiceCImpl(ctx context.Context) (ServiceC, error) {
	return &ServiceCImpl{}, nil
}

func (s *ServiceCImpl) NoDep(ctx context.Context) (float64, error) {
	return sleep("c"), nil
}
