package workflow

import (
	"context"
	"math/rand"
)

type ServiceC interface {
	NoDep(ctx context.Context, m int, n int, k int) (float64, error)
	Calls_D(ctx context.Context, m int, n int, k int, prob int) (float64, error)
}

type ServiceCImpl struct {
	serviceD ServiceD
}

func NewServiceCImpl(ctx context.Context, serviced ServiceD) (ServiceC, error) {
	return &ServiceCImpl{serviced}, nil
}

func (s *ServiceCImpl) NoDep(ctx context.Context, m int, n int, k int) (float64, error) {
	return matmul(m, n, k, "c"), nil
}

func (s *ServiceCImpl) Calls_D(ctx context.Context, m int, n int, k int, probD int) (float64, error) {
	var res float64

	local_res := matmul(m, n, k, "c")
	res += local_res

	choice := rand.Intn(100)

	if choice < probD {
		res, err := s.serviceD.NoDep(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += res
	}

	return res, nil
}
