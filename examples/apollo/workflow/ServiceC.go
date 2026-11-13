package workflow

import (
	"context"
)

type ServiceC interface {
	NoDep(ctx context.Context) (float64, error)
	Route(ctx context.Context, path int) (float64, error)
	Chain(ctx context.Context) (float64, error)
	Random(ctx context.Context) (float64, error)
}

type ServiceCImpl struct {
	serviceD ServiceD
	serviceE ServiceE
}

func NewServiceCImpl(ctx context.Context, d ServiceD, e ServiceE) (ServiceC, error) {
	return &ServiceCImpl{d, e}, nil
}

func (s *ServiceCImpl) NoDep(ctx context.Context) (float64, error) {
	return sleep("c"), nil
}

func (s *ServiceCImpl) Route(ctx context.Context, path int) (float64, error) {
	res := work(10)
	var r float64
	var err error
	if path == 1 {
		r, err = s.serviceD.Random(ctx)
	} else {
		r, err = s.serviceE.Random(ctx)
	}
	return res + r, err
}

func (s *ServiceCImpl) Chain(ctx context.Context) (float64, error) {
	res := work(2)
	r, err := s.serviceD.Chain(ctx)
	return res + r, err
}

func (s *ServiceCImpl) Random(ctx context.Context) (float64, error) {
	return work(150), nil
}
