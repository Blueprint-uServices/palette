package workflow

import (
	"context"
	"math/rand"
)

type ServiceC interface {
	NoDep(ctx context.Context, m int, n int, k int) (float64, error)
	D_NoDep_100(ctx context.Context, m int, n int, k int) (float64, error)
	D_NoDep_60(ctx context.Context, m int, n int, k int) (float64, error)
}

type ServiceCImpl struct {
	serviceD ServiceD
}

func NewServiceCImpl(ctx context.Context, serviced ServiceD) (ServiceC, error) {
	return &ServiceCImpl{serviced}, nil
}

func (s *ServiceCImpl) NoDep(ctx context.Context, m int, n int, k int) (float64, error) {
	return matmul(m, n, k), nil
}

func (s *ServiceCImpl) D_NoDep_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k)
	res += local_res

	// Always call A.NoDep
	res, err := s.serviceD.NoDep(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += res

	return res, nil
}

func (s *ServiceCImpl) D_NoDep_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k)
	res += local_res

	choice := rand.Intn(100)

	// 60% probability of calling A.NoDep
	if choice < 60 {
		res, err := s.serviceD.NoDep(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += res
	}

	return res, nil
}
