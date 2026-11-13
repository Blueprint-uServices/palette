package workflow

import (
	"context"
)

type ServiceF interface {
	Route(ctx context.Context) (float64, error)
	Relay(ctx context.Context) (float64, error)
	Work(ctx context.Context) (float64, error)
}

type ServiceFImpl struct {
	serviceB ServiceB
}

func NewServiceFImpl(ctx context.Context, b ServiceB) (ServiceF, error) {
	return &ServiceFImpl{b}, nil
}

func (s *ServiceFImpl) Route(ctx context.Context) (float64, error) {
	res := work(150)
	r, err := s.serviceB.Route(ctx, 2)
	return res + r, err
}

func (s *ServiceFImpl) Relay(ctx context.Context) (float64, error) {
	res := work(150)
	r, err := s.serviceB.Relay(ctx, 2)
	return res + r, err
}

func (s *ServiceFImpl) Work(ctx context.Context) (float64, error) {
	res := work(150)
	r, err := s.serviceB.Work(ctx, 2)
	return res + r, err
}
