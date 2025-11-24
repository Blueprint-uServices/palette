package workflow

import (
	"context"
	"fmt"
	"math/rand"
	"runtime"
	"sync"
	"time"
)

type ServiceA interface {
	// 0 - No dependency
	NoDep(ctx context.Context, m int, n int, k int) (float64, error)

	// 1 - Single-level nested
	Calls_B(ctx context.Context, m int, n int, k int, probB int) (float64, error)
	Calls_B_Then_Calls_C(ctx context.Context, m int, n int, k int, probB int, probC int) (float64, error)
	Calls_B_And_Calls_C_Conc(ctx context.Context, m int, n int, k int, probB int, probC int) (float64, error)

	// 2 - Two-level nested
	Calls_B_Which_Calls_C(ctx context.Context, m int, n int, k int, probB int, probC int) (float64, error)

	// 3 - Three-level nested
	Calls_B_Which_Calls_C_Which_Calls_D(ctx context.Context, m int, n int, k int, probB int, probC int, probD int) (float64, error)
}

type ServiceAImpl struct {
	serviceB ServiceB
	serviceC ServiceC
}

func NewServiceAImpl(ctx context.Context, serviceB ServiceB, serviceC ServiceC) (ServiceA, error) {
	a := &ServiceAImpl{serviceB, serviceC}
	go a.gcs()
	return a, nil
}

func (s *ServiceAImpl) gcs() {
	for {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		fmt.Println("Number of GCs", m.NumGC)
		time.Sleep(1 * time.Second)
	}
}

func (s *ServiceAImpl) NoDep(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	local_res := matmul(m, n, k, "a")
	res += local_res
	return res, nil
}

func (s *ServiceAImpl) Calls_B(ctx context.Context, m int, n int, k int, probB int) (float64, error) {
	println("Hello A")
	var res float64
	res += matmul(m, n, k, "a")

	if rand.Intn(100) < probB {
		call_res, err := s.serviceB.NoDep(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += call_res
	}
	return res, nil
}

func (s *ServiceAImpl) Calls_B_Then_Calls_C(ctx context.Context, m int, n int, k int, probB int, probC int) (float64, error) {
	var res float64
	res += matmul(m, n, k, "a")

	if rand.Intn(100) < probB {
		b_res, err := s.serviceB.NoDep(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += b_res
	}

	if rand.Intn(100) < probC {
		c_res, err := s.serviceC.NoDep(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += c_res
	}

	return res, nil
}

func (s *ServiceAImpl) Calls_B_And_Calls_C_Conc(ctx context.Context, m int, n int, k int, probB int, probC int) (float64, error) {
	var res float64
	res += matmul(m, n, k, "a")

	var wg sync.WaitGroup
	var err1, err2 error
	var b_res, c_res float64

	if rand.Intn(100) < probB {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b_res, err1 = s.serviceB.NoDep(ctx, m/2, n/2, k/2)
		}()
	}
	if rand.Intn(100) < probC {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c_res, err2 = s.serviceC.NoDep(ctx, m/2, n/2, k/2)
		}()
	}

	wg.Wait()
	if err1 != nil {
		return res, err1
	}
	if err2 != nil {
		return res, err2
	}
	res += b_res + c_res
	return res, nil
}

func (s *ServiceAImpl) Calls_B_Which_Calls_C(ctx context.Context, m int, n int, k int, probB int, probC int) (float64, error) {
	var res float64
	res += matmul(m, n, k, "a")

	if rand.Intn(100) < probB {
		b_res, err := s.serviceB.Calls_C(ctx, m/2, n/2, k/2, probC)
		if err != nil {
			return res, err
		}
		res += b_res
	}
	return res, nil
}

func (s *ServiceAImpl) Calls_B_Which_Calls_C_Which_Calls_D(ctx context.Context, m int, n int, k int, probB int, probC int, probD int) (float64, error) {
	var res float64
	res += matmul(m, n, k, "a")

	if rand.Intn(100) < probB {
		call_res, err := s.serviceB.Calls_C_Which_Calls_D(ctx, m/2, n/2, k/2, probC, probD)
		if err != nil {
			return res, err
		}
		res += call_res
	}
	return res, nil
}
