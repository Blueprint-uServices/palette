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
	Multiple_Mixed_Downstream(ctx context.Context, prob int) (float64, error)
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

	if rand.Intn(100) < prob {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bRes, err1 = s.serviceB.NoDep(ctx)
		}()
	}
	if rand.Intn(100) < prob {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cRes, err2 = s.serviceC.NoDep(ctx)
		}()
	}
	if rand.Intn(100) < prob {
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

	if rand.Intn(100) < prob {
		bRes, err := s.serviceB.NoDep(ctx)
		if err != nil {
			return res, err
		}
		res += bRes
	}

	if rand.Intn(100) < prob {
		cRes, err := s.serviceC.NoDep(ctx)
		if err != nil {
			return res, err
		}
		res += cRes
	}

	if rand.Intn(100) < prob {
		dRes, err := s.serviceD.NoDep(ctx)
		if err != nil {
			return res, err
		}
		res += dRes
	}
	return res, nil
}

// Multiple_Mixed_Downstream calls B, C and D one after another and then calls
// the same three again all at once. Every other API here is shaped one way
// throughout, so a model that assumes a single execution pattern can still match
// it; this one cannot be matched by either assumption. With the default sleep
// times a full run waits 100+50+25 for the serial half and max(100,50,25) for
// the concurrent half, so it lands between what a wholly serial reading and a
// wholly concurrent reading of the same calls would predict.
func (s *ServiceAImpl) Multiple_Mixed_Downstream(ctx context.Context, prob int) (float64, error) {
	var res float64
	res += sleep("a")

	// Serial half. Each call finishes before the next begins, so each becomes a
	// state of its own.
	if rand.Intn(100) < prob {
		bRes, err := s.serviceB.NoDep(ctx)
		if err != nil {
			return res, err
		}
		res += bRes
	}

	if rand.Intn(100) < prob {
		cRes, err := s.serviceC.NoDep(ctx)
		if err != nil {
			return res, err
		}
		res += cRes
	}

	if rand.Intn(100) < prob {
		dRes, err := s.serviceD.NoDep(ctx)
		if err != nil {
			return res, err
		}
		res += dRes
	}

	// Concurrent half. The same three callees, issued together, so they overlap
	// and fall into one state.
	var wg sync.WaitGroup
	var err1, err2, err3 error
	var bConc, cConc, dConc float64

	if rand.Intn(100) < prob {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bConc, err1 = s.serviceB.NoDep(ctx)
		}()
	}
	if rand.Intn(100) < prob {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cConc, err2 = s.serviceC.NoDep(ctx)
		}()
	}
	if rand.Intn(100) < prob {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dConc, err3 = s.serviceD.NoDep(ctx)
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
	res += bConc + cConc + dConc
	return res, nil
}
