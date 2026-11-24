package workflow

import (
	"context"
)

type ServiceD interface {
	NoDep(ctx context.Context) (float64, error)
	Chain(ctx context.Context) (float64, error)
	Random(ctx context.Context) (float64, error)
}

type ServiceDImpl struct {
	serviceE ServiceE
}

func NewServiceDImpl(ctx context.Context, e ServiceE) (ServiceD, error) {
	return &ServiceDImpl{e}, nil
}

func (s *ServiceDImpl) NoDep(ctx context.Context) (float64, error) {
	return sleep("d"), nil
}

func (s *ServiceDImpl) Chain(ctx context.Context) (float64, error) {
	res := work(2)
	r, err := s.serviceE.Chain(ctx)
	return res + r, err
}

func (s *ServiceDImpl) Random(ctx context.Context) (float64, error) {
	return work(40), nil
}
