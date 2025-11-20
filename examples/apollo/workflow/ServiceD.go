package workflow

import (
	"context"
)

type ServiceD interface {
	NoDep(ctx context.Context, m int, n int, k int) (float64, error)
}

type ServiceDImpl struct{}

func NewServiceDImpl(ctx context.Context) (ServiceD, error) {
	return &ServiceDImpl{}, nil
}

func (s *ServiceDImpl) NoDep(ctx context.Context, m int, n int, k int) (float64, error) {
	return matmul(m, n, k, "d"), nil
}
