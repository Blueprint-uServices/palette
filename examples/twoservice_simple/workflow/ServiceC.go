package workflow

import (
	"context"

	"golang.org/x/exp/rand"
)

type ServiceC interface {
	Zot(ctx context.Context, m int, n int, k int) (float64, error)
}

type ServiceCImpl struct {
	serviceB ServiceB
}

func NewServiceCImpl(ctx context.Context, serviceB ServiceB) (ServiceC, error) {
	return &ServiceCImpl{serviceB}, nil
}

func (s *ServiceCImpl) Zot(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	local_res := matmul(m, n, k)
	res += local_res

	choice := rand.Intn(100)

	// 80% probability of calling Bar
	if choice < 80 {
		bar_res, err := s.serviceB.Bar(ctx, m*4, n*4, k*4)
		if err != nil {
			return res, err
		}
		res += bar_res
	}

	return res, nil
}
