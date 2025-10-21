package workloadgen

import (
	"context"
	"flag"
	"fmt"
	"reflect"
	"time"

	"github.com/blueprint-uservices/blueprint/runtime/core/workload"
	"github.com/blueprint-uservices/palette/apollo/workflow"
)

// Workload specific flags
var outfile = flag.String("outfile", "stats.csv", "Outfile where individual request information will be stored")
var duration = flag.String("duration", "1m", "Duration for which the workload should be run")
var tput = flag.Int64("tput", 100, "Desired throughput")
var target = flag.String("target", "RunCalls_B", "API to invoke workload for")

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

// -------------------- Wrappers for ServiceA methods --------------------

const Prob = 100

func (w *complexWldGen) RunCalls_B(ctx context.Context) workload.Stat {
	m, n, k := 512, 512, 512
	return statWrapper(func() error {
		_, err := w.serviceA.Calls_B(ctx, m, n, k, Prob)
		return err
	})
}

func (w *complexWldGen) RunCalls_B_Then_Calls_C(ctx context.Context) workload.Stat {
	m, n, k := 256, 256, 256
	return statWrapper(func() error {
		_, err := w.serviceA.Calls_B_Then_Calls_C(ctx, m, n, k, Prob, Prob)
		return err
	})
}

func (w *complexWldGen) RunCalls_B_And_Calls_C_Conc(ctx context.Context) workload.Stat {
	m, n, k := 256, 256, 256
	return statWrapper(func() error {
		_, err := w.serviceA.Calls_B_And_Calls_C_Conc(ctx, m, n, k, Prob, Prob)
		return err
	})
}

func (w *complexWldGen) RunCalls_B_Which_Calls_C(ctx context.Context) workload.Stat {
	m, n, k := 256, 256, 256
	return statWrapper(func() error {
		_, err := w.serviceA.Calls_B_Which_Calls_C(ctx, m, n, k, Prob, Prob)
		return err
	})
}

func (w *complexWldGen) RunCalls_B_Which_Calls_C_Which_Calls_D(ctx context.Context) workload.Stat {
	m, n, k := 256, 256, 256
	return statWrapper(func() error {
		_, err := w.serviceA.Calls_B_Which_Calls_C_Which_Calls_D(ctx, m, n, k, Prob, Prob, Prob)
		return err
	})
}

// -------------------- Run method --------------------

func (w *complexWldGen) Run(ctx context.Context) error {
	wrk := workload.NewWorkload()

	// Add all ServiceA APIs into workload generator

	t := reflect.TypeOf(w)
	v := reflect.ValueOf(w)

	apis := map[string]workload.RequestFunction{}

	for i := 0; i < t.NumMethod(); i++ {
		method := t.Method(i)
		if !reflect.DeepEqual(method.Type, reflect.TypeOf(func(*complexWldGen, context.Context) workload.Stat { return workload.Stat{} })) {
			println(method.Type.String())
			continue
		}

		methodName := method.Name
		fn := v.MethodByName(methodName).Interface().(func(context.Context) workload.Stat)
		apis[methodName] = fn
	}

	if fn, ok := apis[*target]; ok {
		wrk.AddAPI(*target, fn, 100)
	} else {
		fmt.Println("Unknown API:", *target)
		fmt.Println("Available APIs:")
		for k := range apis {
			fmt.Println("  -", k)
		}
	}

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
