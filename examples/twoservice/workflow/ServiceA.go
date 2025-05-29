package workflow

import (
	"context"
	"math/rand"
	"sync"

	"github.com/blueprint-uservices/palette/runtime/mmul"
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
	local_res := mmul.MatrixMultiply(m, n, k)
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

	var wg sync.WaitGroup
	var err1, err2 error
	choice_bat := rand.Intn(100)
	if choice_bat < 60 {
		go func() {
			wg.Add(1)
			defer wg.Done()
			bat_res, err := s.serviceB.Bat(ctx, m, n, k)
			if err != nil {
				err1 = err
			}
			res += bat_res
		}()
	}
	choice_zot := rand.Intn(100)
	if choice_zot < 75 {
		go func() {
			wg.Add(1)
			defer wg.Done()
			zot_res, err := s.serviceB.Zot(ctx, 2*m, n/2, k/2)
			if err != nil {
				err2 = err
			}
			res += zot_res
		}()
	}

	wg.Wait()
	if err1 != nil {
		return res, err1
	}
	if err2 != nil {
		return res, err2
	}

	choice_branch := rand.Intn(100)
	if choice_branch < 60 {
		choice1_res, err := s.serviceB.Choice1(ctx, m, n, k)
		if err != nil {
			return res, nil
		}
		res += choice1_res
	} else {
		choice2_res, err := s.serviceB.Choice2(ctx, m, n, k)
		if err != nil {
			return res, nil
		}
		res += choice2_res
	}

	return res, nil
}
