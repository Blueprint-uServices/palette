package workflow

import (
	"context"
	"math/rand"
)

type ServiceB interface {
	NoDep(ctx context.Context, m int, n int, k int) (float64, error)
	Calls_C(ctx context.Context, m int, n int, k int, probC int) (float64, error)
	Calls_C_Which_Calls_D(ctx context.Context, m int, n int, k int, probC int, probD int) (float64, error)
}

type ServiceBImpl struct {
	servicec ServiceC
}

func NewServiceBImpl(ctx context.Context, servicec ServiceC) (ServiceB, error) {
	return &ServiceBImpl{servicec}, nil
}

func (s *ServiceBImpl) NoDep(ctx context.Context, m int, n int, k int) (float64, error) {
	println("Hello B")
	return matmul(m, n, k, "b"), nil
}

func (s *ServiceBImpl) Calls_C(ctx context.Context, m int, n int, k int, probC int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k, "b")
	res += local_res

	// Always call C.NoDep
	choice := rand.Intn(100)

	if choice < probC {
		res, err := s.servicec.NoDep(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += res
	}

	return res, nil
}

func (s *ServiceBImpl) Calls_C_Which_Calls_D(ctx context.Context, m int, n int, k int, probC int, probD int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k, "b")
	res += local_res

	// Always call C.NoDep
	choice := rand.Intn(100)

	if choice < probC {
		res, err := s.servicec.Calls_D(ctx, m/2, n/2, k/2, probD)
		if err != nil {
			return res, err
		}
		res += res
	}

	return res, nil
}
