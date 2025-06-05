package workflow

import (
	"context"

	"golang.org/x/exp/rand"
)

type ServiceA interface {
	Foo(ctx context.Context, m int, n int, k int) (float64, error)
}

type ServiceAImpl struct {
	serviceB ServiceB
}

func NewServiceAImpl(ctx context.Context, serviceB ServiceB) (ServiceA, error) {
	return &ServiceAImpl{serviceB}, nil
}

func (s *ServiceAImpl) Foo(ctx context.Context, m int, n int, k int) (float64, error) {

	var res float64
	local_res := matmul(m, n, k)
	res += local_res

	choice := rand.Intn(100)

	// 80% probability of calling Bar
	if choice < 80 {
		bar_res, err := s.serviceB.Bar(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += bar_res
	}

	return res, nil
}
