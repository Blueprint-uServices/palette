package workflow

import (
	"context"
)

type ServiceB interface {
	NoDep(ctx context.Context) (float64, error)
	Route(ctx context.Context, path int) (float64, error)
	Relay(ctx context.Context, path int) (float64, error)
	Work(ctx context.Context, path int) (float64, error)
	Chain(ctx context.Context) (float64, error)
	Random(ctx context.Context) (float64, error)
}

type ServiceBImpl struct {
	serviceC ServiceC
	serviceD ServiceD
	serviceE ServiceE
}

func NewServiceBImpl(ctx context.Context, c ServiceC, d ServiceD, e ServiceE) (ServiceB, error) {
	return &ServiceBImpl{c, d, e}, nil
}

func (s *ServiceBImpl) NoDep(ctx context.Context) (float64, error) {
	return sleep("b"), nil
}

func (s *ServiceBImpl) Route(ctx context.Context, path int) (float64, error) {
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

func (s *ServiceBImpl) Relay(ctx context.Context, path int) (float64, error) {
	res := work(10)
	r, err := s.serviceC.Route(ctx, path)
	return res + r, err
}

func (s *ServiceBImpl) Work(ctx context.Context, path int) (float64, error) {
	if path == 1 {
		return work(20), nil
	}
	return work(150), nil
}

func (s *ServiceBImpl) Chain(ctx context.Context) (float64, error) {
	res := work(2)
	r, err := s.serviceC.Chain(ctx)
	return res + r, err
}

func (s *ServiceBImpl) Random(ctx context.Context) (float64, error) {
	return work(80), nil
}
