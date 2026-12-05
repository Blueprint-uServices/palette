package workloadgen

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/blueprint-uservices/blueprint/examples/trainticket/workflow/trainticket"
	"github.com/blueprint-uservices/blueprint/runtime/core/workload"
)

// Workload specific flags
var outfile = flag.String("outfile", "stats.csv", "Outfile where individual request information will be stored")
var duration = flag.String("duration", "1m", "Duration for which the workload should be run")
var tput = flag.Int64("tput", 1000, "Desired throughput")
var target = flag.String("target", "", "Run only this API (PreserveTicketConfirm); default runs all, weighted")
var targets = flag.String("targets", "", "Run these APIs together at equal weight (comma-separated); takes precedence over -target")

type ComplexWorkload interface {
	ImplementsComplexWorkload(ctx context.Context) error
}

type complexWldGen struct {
	ComplexWorkload

	dashboard trainticket.Dashboard
}

func NewComplexWorkload(ctx context.Context, dashboard trainticket.Dashboard) (ComplexWorkload, error) {
	w := &complexWldGen{dashboard: dashboard}
	return w, nil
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

// Preserve reports some failures (trip lookup, seat dispatch, food order) as an empty order
// with a nil error, so an order without an ID counts as an error too.
func (w *complexWldGen) RunPreserveTicketConfirm(ctx context.Context) workload.Stat {
	oti := GenPreserveTicketConfirm()
	return statWrapper(func() error {
		order, err := w.dashboard.PreserveTicketConfirm(ctx, oti)
		if err == nil && order.ID == "" {
			err = fmt.Errorf("preserve returned no order")
		}
		return err
	})
}

func (w *complexWldGen) Run(ctx context.Context) error {
	wrk := workload.NewWorkload()
	apis := map[string]func(context.Context) workload.Stat{
		"PreserveTicketConfirm": w.RunPreserveTicketConfirm,
	}
	if *targets != "" {
		names := strings.Split(*targets, ",")
		// The workload is only valid if the proportions sum to exactly 100, so
		// an uneven split hands the remainder to the first few APIs.
		share, extra := 100/len(names), 100%len(names)
		for i, raw := range names {
			name := strings.TrimSpace(raw)
			fn, ok := apis[name]
			if !ok {
				return fmt.Errorf("unknown target %q", name)
			}
			p := share
			if i < extra {
				p++
			}
			wrk.AddAPI(name, fn, p)
		}
	} else if *target != "" {
		fn, ok := apis[*target]
		if !ok {
			return fmt.Errorf("unknown target %q", *target)
		}
		wrk.AddAPI(*target, fn, 100)
	} else {
		wrk.AddAPI("PreserveTicketConfirm", w.RunPreserveTicketConfirm, 100)
	}
	engine, err := workload.NewEngine(*outfile, *tput, *duration, wrk)

	if err != nil {
		return err
	}
	// Run the workload
	engine.RunOpenLoop(ctx)
	// Print statistics from the workload
	return engine.PrintStats()
}

func (w *complexWldGen) ImplementsComplexWorkload(context.Context) error {
	return nil
}
