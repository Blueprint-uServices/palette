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
	NoDep(ctx context.Context) (float64, error)
	Single_Downstream(ctx context.Context, prob int) (float64, error)
	Multiple_MuEx_Downstream(ctx context.Context, prob int) (float64, error)
	Multiple_Conc_Downstream(ctx context.Context, prob int) (float64, error)
	Multiple_Serial_Downstream(ctx context.Context, prob int) (float64, error)
}

type ServiceAImpl struct {
	serviceB ServiceB
	serviceC ServiceC
	serviceD ServiceD
}

func NewServiceAImpl(ctx context.Context, b ServiceB, c ServiceC, d ServiceD) (ServiceA, error) {
	a := &ServiceAImpl{b, c, d}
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

func (s *ServiceAImpl) NoDep(ctx context.Context) (float64, error) {
	var res float64
	localRes := sleep("a")
	res += localRes
	return res, nil
}

func (s *ServiceAImpl) Single_Downstream(ctx context.Context, prob int) (float64, error) {
	var res float64
	res += sleep("a")

	if rand.Intn(100) < prob {
		callRes, err := s.serviceB.NoDep(ctx)
		if err != nil {
			return res, err
		}
		res += callRes
	}
	return res, nil
}

func (s *ServiceAImpl) Multiple_MuEx_Downstream(ctx context.Context, prob int) (float64, error) {
	var res float64
	res += sleep("a")
	randomNum := rand.Intn(3)

	if rand.Intn(100) < prob {
		if randomNum == 0 {
			bRes, err := s.serviceB.NoDep(ctx)
			if err != nil {
				return res, err
			}
			res += bRes
		} else if randomNum == 1 {
			cRes, err := s.serviceC.NoDep(ctx)
			if err != nil {
				return res, err
			}
			res += cRes
		} else {
			dRes, err := s.serviceD.NoDep(ctx)
			if err != nil {
				return res, err
			}
			res += dRes
		}
	}

	return res, nil
}

func (s *ServiceAImpl) Multiple_Conc_Downstream(ctx context.Context, prob int) (float64, error) {
	var res float64
	res += sleep("a")

	var wg sync.WaitGroup
	var err1, err2, err3 error
	var bRes, cRes, dRes float64

	var make_down_call = rand.Intn(100)

	if make_down_call < prob {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bRes, err1 = s.serviceB.NoDep(ctx)
		}()
	}
	if make_down_call < prob {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cRes, err2 = s.serviceC.NoDep(ctx)
		}()
	}
	if make_down_call < prob {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dRes, err3 = s.serviceD.NoDep(ctx)
		}()
	}

	wg.Wait()
	if err1 != nil {
		return res, err1
	}
	if err2 != nil {
		return res, err2
	}
	if err3 != nil {
		return res, err3
	}
	res += bRes + cRes + dRes
	return res, nil
}

func (s *ServiceAImpl) Multiple_Serial_Downstream(ctx context.Context, prob int) (float64, error) {
	var res float64
	res += sleep("a")

	var make_down_call = rand.Intn(100)

	if make_down_call < prob {
		bRes, err := s.serviceB.NoDep(ctx)
		if err != nil {
			return res, err
		}
		res += bRes
	}

	if make_down_call < prob {
		cRes, err := s.serviceC.NoDep(ctx)
		if err != nil {
			return res, err
		}
		res += cRes
	}

	if make_down_call < prob {
		dRes, err := s.serviceD.NoDep(ctx)
		if err != nil {
			return res, err
		}
		res += dRes
	}
	return res, nil
}
