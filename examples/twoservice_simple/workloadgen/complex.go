package workloadgen

import (
	"context"
	"flag"
	"time"

	"github.com/blueprint-uservices/blueprint/runtime/core/workload"
	"github.com/blueprint-uservices/palette/examples/twoservice_simple/workflow"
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
	serviceC workflow.ServiceC
}

func NewComplexWorkload(ctx context.Context, serviceA workflow.ServiceA, serviceC workflow.ServiceC) (ComplexWorkload, error) {
	return &complexWldGen{serviceA: serviceA, serviceC: serviceC}, nil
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

func (w *complexWldGen) RunFoo(ctx context.Context) workload.Stat {
	m := 32
	n := 32
	k := 32
	return statWrapper(func() error {
		_, err := w.serviceA.Foo(ctx, m, n, k)

		return err
	})
}

func (w *complexWldGen) RunZot(ctx context.Context) workload.Stat {
	m := 32
	n := 32
	k := 32
	return statWrapper(func() error {
		_, err := w.serviceC.Zot(ctx, m, n, k)

		return err
	})
}

func (w *complexWldGen) Run(ctx context.Context) error {
	// Configure an open-loop workload for executing requests against the initialized system
	wrk := workload.NewWorkload()
	// Configure the workload with the client side generators for the various APIs and their respective proportions
	wrk.AddAPI("Foo", w.RunFoo, 50)
	wrk.AddAPI("Zot", w.RunZot, 50)
	// Initialize the engine
	engine, err := workload.NewEngine(*outfile, *tput, *duration, wrk)
	if err != nil {
		return err
	}
	// Run the workload
	engine.RunOpenLoop(ctx)
	// Print statistics from the workload
	return engine.PrintStats()
}

func (w *complexWldGen) ImplementsComplexWorkload(ctx context.Context) error {
	return nil
}
