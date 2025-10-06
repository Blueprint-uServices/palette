package workflow

import (
	"context"
	"math/rand"
	"sync"
)

type ServiceA interface {
	// 0 - No dependency
	NoDep(ctx context.Context, m int, n int, k int) (float64, error)

	// 1 - Single-level nested
	B_NoDep_100(ctx context.Context, m int, n int, k int) (float64, error)
	B_NoDep_60(ctx context.Context, m int, n int, k int) (float64, error)
	B_NoDep_50_then_C_NoDep_50(ctx context.Context, m int, n int, k int) (float64, error)
	B_NoDep_100_conc_C_NoDep_100(ctx context.Context, m int, n int, k int) (float64, error)
	B_NoDep_50_conc_C_NoDep_50(ctx context.Context, m int, n int, k int) (float64, error)

	// 2 - Two-level nested
	B_C_NoDep_100_100(ctx context.Context, m int, n int, k int) (float64, error)
	B_C_NoDep_100_60(ctx context.Context, m int, n int, k int) (float64, error)
	B_C_NoDep_60_100(ctx context.Context, m int, n int, k int) (float64, error)
	B_C_NoDep_60_60(ctx context.Context, m int, n int, k int) (float64, error)

	// 3 - Three-level nested
	B_C_D_NoDep_100_100_100(ctx context.Context, m int, n int, k int) (float64, error)
	B_C_D_NoDep_100_100_60(ctx context.Context, m int, n int, k int) (float64, error)
	B_C_D_NoDep_100_60_100(ctx context.Context, m int, n int, k int) (float64, error)
	B_C_D_NoDep_100_60_60(ctx context.Context, m int, n int, k int) (float64, error)
	B_C_D_NoDep_60_100_100(ctx context.Context, m int, n int, k int) (float64, error)
	B_C_D_NoDep_60_100_60(ctx context.Context, m int, n int, k int) (float64, error)
	B_C_D_NoDep_60_60_100(ctx context.Context, m int, n int, k int) (float64, error)
	B_C_D_NoDep_60_60_60(ctx context.Context, m int, n int, k int) (float64, error)
}

type ServiceAImpl struct {
	serviceB ServiceB
	serviceC ServiceC
}

func NewServiceAImpl(ctx context.Context, serviceB ServiceB, serviceC ServiceC) (ServiceA, error) {
	return &ServiceAImpl{serviceB, serviceC}, nil
}

// 0
func (s *ServiceAImpl) NoDep(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	local_res := matmul(m, n, k)
	res += local_res
	return res, nil
}

// 1
func (s *ServiceAImpl) B_NoDep_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	call_res, err := s.serviceB.NoDep(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += call_res
	return res, nil
}

func (s *ServiceAImpl) B_NoDep_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	if rand.Intn(100) < 60 {
		call_res, err := s.serviceB.NoDep(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += call_res
	}
	return res, nil
}

func (s *ServiceAImpl) B_NoDep_50_then_C_NoDep_50(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	if rand.Intn(100) < 50 {
		b_res, err := s.serviceB.NoDep(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += b_res

		if rand.Intn(100) < 50 {
			c_res, err := s.serviceC.NoDep(ctx, m/2, n/2, k/2)
			if err != nil {
				return res, err
			}
			res += c_res
		}
	}
	return res, nil
}

func (s *ServiceAImpl) B_NoDep_100_conc_C_NoDep_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	var wg sync.WaitGroup
	var err1, err2 error
	var b_res, c_res float64

	wg.Add(2)

	go func() {
		defer wg.Done()
		b_res, err1 = s.serviceB.NoDep(ctx, m/2, n/2, k/2)
	}()

	go func() {
		defer wg.Done()
		c_res, err2 = s.serviceC.NoDep(ctx, m/2, n/2, k/2)
	}()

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

func (s *ServiceAImpl) B_NoDep_50_conc_C_NoDep_50(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	var wg sync.WaitGroup
	var err1, err2 error
	var b_res, c_res float64

	if rand.Intn(100) < 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b_res, err1 = s.serviceB.NoDep(ctx, m/2, n/2, k/2)
		}()
	}
	if rand.Intn(100) < 50 {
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

// 2
func (s *ServiceAImpl) B_C_NoDep_100_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	b_res, err := s.serviceB.C_NoDep_100(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += b_res
	return res, nil
}

func (s *ServiceAImpl) B_C_NoDep_100_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	b_res, err := s.serviceB.C_NoDep_60(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += b_res
	return res, nil
}

func (s *ServiceAImpl) B_C_NoDep_60_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	if rand.Intn(100) < 60 {
		b_res, err := s.serviceB.C_NoDep_100(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += b_res
	}
	return res, nil
}

func (s *ServiceAImpl) B_C_NoDep_60_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	if rand.Intn(100) < 60 {
		b_res, err := s.serviceB.C_NoDep_60(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += b_res
	}
	return res, nil
}

// 3
func (s *ServiceAImpl) B_C_D_NoDep_100_100_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	call_res, err := s.serviceB.C_D_NoDep_100_100(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += call_res
	return res, nil
}

func (s *ServiceAImpl) B_C_D_NoDep_100_100_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	call_res, err := s.serviceB.C_D_NoDep_100_60(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += call_res
	return res, nil
}

func (s *ServiceAImpl) B_C_D_NoDep_100_60_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	call_res, err := s.serviceB.C_D_NoDep_60_100(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += call_res
	return res, nil
}

func (s *ServiceAImpl) B_C_D_NoDep_100_60_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	call_res, err := s.serviceB.C_D_NoDep_60_60(ctx, m/2, n/2, k/2)
	if err != nil {
		return res, err
	}
	res += call_res
	return res, nil
}

func (s *ServiceAImpl) B_C_D_NoDep_60_100_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	if rand.Intn(100) < 60 {
		call_res, err := s.serviceB.C_D_NoDep_100_100(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += call_res
	}
	return res, nil
}

func (s *ServiceAImpl) B_C_D_NoDep_60_100_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	if rand.Intn(100) < 60 {
		call_res, err := s.serviceB.C_D_NoDep_100_60(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += call_res
	}
	return res, nil
}

func (s *ServiceAImpl) B_C_D_NoDep_60_60_100(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	if rand.Intn(100) < 60 {
		call_res, err := s.serviceB.C_D_NoDep_60_100(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += call_res
	}
	return res, nil
}

func (s *ServiceAImpl) B_C_D_NoDep_60_60_60(ctx context.Context, m int, n int, k int) (float64, error) {
	var res float64
	res += matmul(m, n, k)

	if rand.Intn(100) < 60 {
		call_res, err := s.serviceB.C_D_NoDep_60_60(ctx, m/2, n/2, k/2)
		if err != nil {
			return res, err
		}
		res += call_res
	}
	return res, nil
}
