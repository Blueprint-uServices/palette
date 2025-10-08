package workloadgen

import (
	"context"
	"flag"
	"time"

	"github.com/blueprint-uservices/blueprint/runtime/core/workload"
	"github.com/blueprint-uservices/palette/apollo/workflow"
)

// Workload specific flags
var outfile = flag.String("outfile", "stats.csv", "Outfile where individual request information will be stored")
var duration = flag.String("duration", "1m", "Duration for which the workload should be run")
var tput = flag.Int64("tput", 100, "Desired throughput")

type ComplexWorkload interface {
	ImplementsComplexWorkload(ctx context.Context) error
}

type complexWldGen struct {
	ComplexWorkload
	serviceA workflow.ServiceA
}

func NewComplexWorkload(ctx context.Context, serviceA workflow.ServiceA) (ComplexWorkload, error) {
	return &complexWldGen{serviceA: serviceA}, nil
}

type FnType func() error

func statWrapper(fn FnType) workload.Stat {
	start := time.Now()
	err := fn()
	duration := time.Since(start)
	s := workload.Stat{}
	s.Start = start.UnixNano()
	s.Duration = duration.Nanoseconds()
	s.IsError = (err != nil)
	return s
}

// -------------------- Wrappers for all ServiceA methods --------------------

func (w *complexWldGen) RunNoDep(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.NoDep(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_NoDep_100(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_NoDep_100(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_NoDep_60(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_NoDep_60(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_NoDep_50_then_C_NoDep_50(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_NoDep_50_then_C_NoDep_50(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_NoDep_100_conc_C_NoDep_100(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_NoDep_100_conc_C_NoDep_100(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_NoDep_50_Conc_C_NoDep_50(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_NoDep_50_conc_C_NoDep_50(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_NoDep_100_100(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_NoDep_100_100(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_NoDep_100_60(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_NoDep_100_60(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_NoDep_60_100(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_NoDep_60_100(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_NoDep_60_60(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_NoDep_60_60(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_D_NoDep_100_100_100(ctx context.Context) workload.Stat {
	m, n, k := 64, 64, 64
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_D_NoDep_100_100_100(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_A_NoDep_100_100_60(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_D_NoDep_100_100_60(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_A_NoDep_100_60_100(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_D_NoDep_100_60_100(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_A_NoDep_100_60_60(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_D_NoDep_100_60_60(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_A_NoDep_60_100_100(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_D_NoDep_60_100_100(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_A_NoDep_60_100_60(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_D_NoDep_60_100_60(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_A_NoDep_60_60_100(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_D_NoDep_60_60_100(ctx, m, n, k)
		return err
	})
}

func (w *complexWldGen) RunB_C_A_NoDep_60_60_60(ctx context.Context) workload.Stat {
	m, n, k := 32, 32, 32
	return statWrapper(func() error {
		_, err := w.serviceA.B_C_D_NoDep_60_60_60(ctx, m, n, k)
		return err
	})
}

// -------------------- Run method --------------------

func (w *complexWldGen) Run(ctx context.Context) error {
	wrk := workload.NewWorkload()

	// Add all ServiceA APIs into workload generator
	//0
	//wrk.AddAPI("NoDep", w.RunNoDep, 100)

	//1
	//wrk.AddAPI("B_NoDep_100", w.RunB_NoDep_100, 50)
	//wrk.AddAPI("B_NoDep_60", w.RunB_NoDep_60, 50)

	//1 serial
	//wrk.AddAPI("B_NoDep_50_then_C_NoDep_50", w.RunB_NoDep_50_then_C_NoDep_50, 100)

	//1 conc
	//wrk.AddAPI("B_NoDep_100_Conc_C_NoDep_100", w.RunB_NoDep_100_conc_C_NoDep_100, 50)
	//wrk.AddAPI("B_NoDep_50_Conc_C_NoDep_50", w.RunB_NoDep_50_Conc_C_NoDep_50, 50)

	//2
	//wrk.AddAPI("B_C_NoDep_100_100", w.RunB_C_NoDep_100_100, 25)
	//wrk.AddAPI("B_C_NoDep_100_60", w.RunB_C_NoDep_100_60, 25)
	//wrk.AddAPI("B_C_NoDep_60_100", w.RunB_C_NoDep_60_100, 25)
	//wrk.AddAPI("B_C_NoDep_60_60", w.RunB_C_NoDep_60_60, 25)

	//3
	wrk.AddAPI("B_C_D_NoDep_100_100_100", w.RunB_C_D_NoDep_100_100_100, 20)
	wrk.AddAPI("B_C_D_NoDep_100_100_60", w.RunB_C_A_NoDep_100_100_60, 10)
	wrk.AddAPI("B_C_D_NoDep_100_60_100", w.RunB_C_A_NoDep_100_60_100, 10)
	wrk.AddAPI("B_C_D_NoDep_100_60_60", w.RunB_C_A_NoDep_100_60_60, 10)
	wrk.AddAPI("B_C_D_NoDep_60_100_100", w.RunB_C_A_NoDep_60_100_100, 10)
	wrk.AddAPI("B_C_D_NoDep_60_100_60", w.RunB_C_A_NoDep_60_100_60, 10)
	wrk.AddAPI("B_C_D_NoDep_60_60_100", w.RunB_C_A_NoDep_60_60_100, 10)
	wrk.AddAPI("B_C_D_NoDep_60_60_60", w.RunB_C_A_NoDep_60_60_60, 20)

	engine, err := workload.NewEngine(*outfile, *tput, *duration, wrk)
	if err != nil {
		return err
	}

	engine.RunOpenLoop(ctx)
	return engine.PrintStats()
}

func (w *complexWldGen) ImplementsComplexWorkload(ctx context.Context) error {
	return nil
}
