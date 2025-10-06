package workflow

import (
	"context"
	"math/rand"
)

type ServiceB interface {
	NoDep(ctx context.Context, m int, n int, k int) (float64, error)
	C_NoDep_100(ctx context.Context, m int, n int, k int) (float64, error)
	C_NoDep_60(ctx context.Context, m int, n int, k int) (float64, error)
	C_D_NoDep_100_100(ctx context.Context, m int, n int, k int) (float64, error)
	C_D_NoDep_100_60(ctx context.Context, m int, n int, k int) (float64, error)
	C_D_NoDep_60_100(ctx context.Context, m int, n int, k int) (float64, error)
	C_D_NoDep_60_60(ctx context.Context, m int, n int, k int) (float64, error)
}

type ServiceBImpl struct {
	servicec ServiceC
}

func NewServiceBImpl(ctx context.Context, servicec ServiceC) (ServiceB, error) {
	return &ServiceBImpl{servicec}, nil
}

func (s *ServiceBImpl) NoDep(ctx context.Context, m int, n int, k int) (float64, error) {
	return matmul(m, n, k), nil
}

func (s *ServiceBImpl) C_NoDep_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k)
	res += local_res

	// Always call C.NoDep
	call_res, err := s.servicec.NoDep(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += call_res

	return res, nil
}

func (s *ServiceBImpl) C_NoDep_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k)
	res += local_res

	choice := rand.Intn(100)
	if choice < 60 {
		call_res, err := s.servicec.NoDep(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += call_res
	}

	return res, nil
}

func (s *ServiceBImpl) C_D_NoDep_100_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k)
	res += local_res

	// Always call C.NoDep
	call_res, err := s.servicec.D_NoDep_100(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += call_res

	return res, nil
}

func (s *ServiceBImpl) C_D_NoDep_100_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k)
	res += local_res

	// Always call A.NoDep_60
	call_res, err := s.servicec.D_NoDep_60(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += call_res

	return res, nil
}

func (s *ServiceBImpl) C_D_NoDep_60_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k)
	res += local_res

	choice := rand.Intn(100)
	if choice < 60 {
		// Call A.NoDep_100
		call_res, err := s.servicec.D_NoDep_100(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += call_res
	}

	return res, nil
}

func (s *ServiceBImpl) C_D_NoDep_60_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k)
	res += local_res

	choice := rand.Intn(100)
	if choice < 60 {
		// Call A.NoDep_60
		call_res, err := s.servicec.D_NoDep_60(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += call_res
	}

	return res, nil
}
