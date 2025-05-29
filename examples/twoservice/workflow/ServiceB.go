package workflow

import (
	"context"

	"github.com/blueprint-uservices/palette/runtime/mmul"
)

type ServiceB interface {
	Bar(ctx context.Context, m int, n int, k int) (float64, error)
	Bat(ctx context.Context, m int, n int, k int) (float64, error)
	Zot(ctx context.Context, m int, n int, k int) (float64, error)
	Choice1(ctx context.Context, m int, n int, k int) (float64, error)
	Choice2(ctx context.Context, m int, n int, k int) (float64, error)
}

type ServiceBImpl struct{}

func NewServiceBImpl(ctx context.Context) (ServiceB, error) {
	return &ServiceBImpl{}, nil
}

func (s *ServiceBImpl) Bar(ctx context.Context, m int, n int, k int) (float64, error) {
	return mmul.MatrixMultiply(m, n, k), nil
}

func (s *ServiceBImpl) Bat(ctx context.Context, m int, n int, k int) (float64, error) {
	return mmul.MatrixMultiply(m, n, k), nil
}

func (s *ServiceBImpl) Zot(ctx context.Context, m int, n int, k int) (float64, error) {
	return mmul.MatrixMultiply(m, n, k), nil
}

func (s *ServiceBImpl) Choice1(ctx context.Context, m int, n int, k int) (float64, error) {
	return mmul.MatrixMultiply(m, n, k), nil
}

func (s *ServiceBImpl) Choice2(ctx context.Context, m int, n int, k int) (float64, error) {
	return mmul.MatrixMultiply(m, n, k), nil
}
