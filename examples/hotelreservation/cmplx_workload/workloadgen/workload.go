package workloadgen

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/blueprint-uservices/blueprint/examples/dsb_hotel/workflow/hotelreservation"
	"github.com/blueprint-uservices/blueprint/runtime/core/workload"
)

// Workload specific flags
var outfile = flag.String("outfile", "stats.csv", "Outfile where individual request information will be stored")
var duration = flag.String("duration", "1m", "Duration for which the workload should be run")
var tput = flag.Int64("tput", 1000, "Desired throughput")
var target = flag.String("target", "", "Run only this API (SearchHandler/RecommendHandler/UserHandler/ReservationHandler); default runs all, weighted")

// Running one API per measurement window leaves each API measured under
// whatever state the machine settled into for that window, and that state
// varies by more than the differences being measured. -targets drives several
// APIs in a single window so they all see the same conditions.
var targets = flag.String("targets", "", "Run these APIs together at equal weight (comma-separated); takes precedence over -target")

type ComplexWorkload interface {
	ImplementsComplexWorkload(ctx context.Context) error
}

type complexWldGen struct {
	ComplexWorkload

	frontend hotelreservation.FrontEndService
}

func NewComplexWorkload(ctx context.Context, frontend hotelreservation.FrontEndService) (ComplexWorkload, error) {
	w := &complexWldGen{frontend: frontend}
	return w, nil
}

type FnType func() error

// DIAG: error messages per API, printed after the stats.
var errCounts sync.Map

func countErr(api string, err error) {
	msg := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) {
		msg = ue.Op + ": " + ue.Err.Error()
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	n, _ := errCounts.LoadOrStore(api+": "+msg, new(int64))
	mu.Lock()
	*n.(*int64)++
	mu.Unlock()
}

var mu sync.Mutex

func printErrs() {
	var lines []string
	errCounts.Range(func(k, v any) bool {
		lines = append(lines, fmt.Sprintf("%8d  %s", *v.(*int64), k))
		return true
	})
	sort.Sort(sort.Reverse(sort.StringSlice(lines)))
	fmt.Println("DIAG errors by API and message:")
	for _, l := range lines {
		fmt.Println(l)
	}
}

func statWrapper(api string, fn FnType) workload.Stat {
	start := time.Now()
	err := fn()
	if err != nil {
		countErr(api, err)
	}
	duration := time.Since(start)
	s := workload.Stat{}
	s.Start = start.UnixNano()
	s.Duration = duration.Nanoseconds()
	s.IsError = (err != nil)
	return s
}

func (w *complexWldGen) RunSearchHandler(ctx context.Context) workload.Stat {
	lat, lon, indate, outdate := GenSearchHandler()
	customerName := "Blueprint User"
	locale := "en"
	return statWrapper("SearchHandler", func() error {
		_, err := w.frontend.SearchHandler(ctx, customerName, indate, outdate, lat, lon, locale)

		return err
	})
}

func (w *complexWldGen) RunUserHandler(ctx context.Context) workload.Stat {
	username, password := GenUserHandler()
	return statWrapper("UserHandler", func() error {
		_, err := w.frontend.UserHandler(ctx, username, password)

		return err
	})
}

func (w *complexWldGen) RunRecommendHandler(ctx context.Context) workload.Stat {
	lat, lon, req := GenRecommendHandler()
	return statWrapper("RecommendHandler", func() error {
		_, err := w.frontend.RecommendHandler(ctx, lat, lon, req, "en")

		return err
	})
}

func (w *complexWldGen) RunReservationHandler(ctx context.Context) workload.Stat {
	indate, outdate, hotelid, username, password, customername, roomnumber := GenReservationHandler()
	return statWrapper("ReservationHandler", func() error {
		_, err := w.frontend.ReservationHandler(ctx, indate, outdate, hotelid, customername, username, password, roomnumber)

		return err
	})
}

func (w *complexWldGen) Run(ctx context.Context) error {
	wrk := workload.NewWorkload()
	apis := map[string]func(context.Context) workload.Stat{
		"SearchHandler":      w.RunSearchHandler,
		"RecommendHandler":   w.RunRecommendHandler,
		"UserHandler":        w.RunUserHandler,
		"ReservationHandler": w.RunReservationHandler,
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
		wrk.AddAPI("SearchHandler", w.RunSearchHandler, 60)
		wrk.AddAPI("RecommendHandler", w.RunRecommendHandler, 38)
		wrk.AddAPI("UserHandler", w.RunUserHandler, 1)
		wrk.AddAPI("ReservationHandler", w.RunReservationHandler, 1)
	}
	engine, err := workload.NewEngine(*outfile, *tput, *duration, wrk)

	if err != nil {
		return err
	}
	// Run the workload
	engine.RunOpenLoop(ctx)
	// Print statistics from the workload
	defer printErrs()
	return engine.PrintStats()
}

func (w *complexWldGen) ImplementsComplexWorkload(context.Context) error {
	return nil
}
