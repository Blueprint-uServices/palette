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
var duration = flag.String("duration", "2m", "Duration for which the workload should be run")
var tput = flag.Int64("tput", 100, "Desired throughput")
var target = flag.String("target", "RunSingle_Downstream", "API to invoke workload for")
var prob = flag.Int("prob", 100, "Probability of making downstream requests")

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

func (w *complexWldGen) RunSingle_Downstream(ctx context.Context) workload.Stat {
	return statWrapper(func() error {
		_, err := w.serviceA.Single_Downstream(ctx, *prob)
		return err
	})
}

func (w *complexWldGen) RunMultiple_MuEx_Downstream(ctx context.Context) workload.Stat {
	return statWrapper(func() error {
		_, err := w.serviceA.Multiple_MuEx_Downstream(ctx, *prob)
		return err
	})
}

func (w *complexWldGen) RunMultiple_Conc_Downstream(ctx context.Context) workload.Stat {
	return statWrapper(func() error {
		_, err := w.serviceA.Multiple_Conc_Downstream(ctx, *prob)
		return err
	})
}

func (w *complexWldGen) RunMultiple_Serial_Downstream(ctx context.Context) workload.Stat {
	return statWrapper(func() error {
		_, err := w.serviceA.Multiple_Serial_Downstream(ctx, *prob)
		return err
	})
}

func (w *complexWldGen) RunMultiple_Mixed_Downstream(ctx context.Context) workload.Stat {
	return statWrapper(func() error {
		_, err := w.serviceA.Multiple_Mixed_Downstream(ctx, *prob)
		return err
	})
}

func (w *complexWldGen) RunChain_Based_Routing(ctx context.Context) workload.Stat {
	return statWrapper(func() error { _, err := w.serviceA.Chain_Based_Routing(ctx); return err })
}

func (w *complexWldGen) RunChain_Based_Nested_Routing(ctx context.Context) workload.Stat {
	return statWrapper(func() error { _, err := w.serviceA.Chain_Based_Nested_Routing(ctx); return err })
}

func (w *complexWldGen) RunChain_Based_LocalExec(ctx context.Context) workload.Stat {
	return statWrapper(func() error { _, err := w.serviceA.Chain_Based_LocalExec(ctx); return err })
}

func (w *complexWldGen) RunMultiple_Pooled_Downstream(ctx context.Context) workload.Stat {
	return statWrapper(func() error { _, err := w.serviceA.Multiple_Pooled_Downstream(ctx); return err })
}

func (w *complexWldGen) RunDeep_Chain(ctx context.Context) workload.Stat {
	return statWrapper(func() error { _, err := w.serviceA.Deep_Chain(ctx); return err })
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
