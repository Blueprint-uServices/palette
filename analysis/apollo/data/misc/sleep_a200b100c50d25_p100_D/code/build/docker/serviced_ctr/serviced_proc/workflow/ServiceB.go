package workflow

import (
	"context"
)

type ServiceB interface {
	NoDep(ctx context.Context) (float64, error)
}

type ServiceBImpl struct{}

func NewServiceBImpl(ctx context.Context) (ServiceB, error) {
	return &ServiceBImpl{}, nil
}

func (s *ServiceBImpl) NoDep(ctx context.Context) (float64, error) {
	return sleep("b"), nil
}
