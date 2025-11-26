package workflow

import (
	"context"
)

type ServiceD interface {
	NoDep(ctx context.Context) (float64, error)
}

type ServiceDImpl struct{}

func NewServiceDImpl(ctx context.Context) (ServiceD, error) {
	return &ServiceDImpl{}, nil
}

func (s *ServiceDImpl) NoDep(ctx context.Context) (float64, error) {
	return sleep("d"), nil
}
