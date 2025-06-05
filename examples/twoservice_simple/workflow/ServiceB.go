package workflow

import "context"

type ServiceB interface {
	Bar(ctx context.Context, m int, n int, k int) (float64, error)
}

type ServiceBImpl struct{}

func NewServiceBImpl(ctx context.Context) (ServiceB, error) {
	return &ServiceBImpl{}, nil
}

func (s *ServiceBImpl) Bar(ctx context.Context, m int, n int, k int) (float64, error) {
	return matmul(m, n, k), nil
}
