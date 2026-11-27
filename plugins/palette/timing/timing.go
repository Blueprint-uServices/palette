// Package timing records how long Palette's stages take: each phase appends one JSON line to the
// file named by PALETTE_TIMINGS (nothing when it is unset), so a harness can collect the timings of
// every step it runs into one file per run.
//
// Phases: "topology" (parsing traces, generating, pruning or downscaling a topology), "fit" (fitting
// the causal models), "codegen" and "docker_build" (instantiation, recorded by the harness).
package timing

import (
	"encoding/json"
	"log"
	"os"
	"runtime"
	"time"
)

// Record is one timed step.
type Record struct {
	Phase   string         `json:"phase"`
	Step    string         `json:"step"`
	Stage   string         `json:"stage,omitempty"`
	Seconds float64        `json:"seconds"`
	Start   time.Time      `json:"start"`
	Host    string         `json:"host"`
	CPUs    int            `json:"cpus"`
	Detail  map[string]any `json:"detail,omitempty"`
}

// Start times a step; call the returned func when it ends, with any sizes worth keeping.
//
//	done := timing.Start("fit", "fit_state_models")
//	... fit ...
//	done(map[string]any{"apis": n})
func Start(phase, step string) func(detail map[string]any) {
	start := time.Now()
	return func(detail map[string]any) {
		Write(Record{Phase: phase, Step: step, Seconds: time.Since(start).Seconds(), Start: start.UTC(), Detail: detail})
	}
}

// Write appends a record to PALETTE_TIMINGS, filling in the stage, host and CPU count.
func Write(r Record) {
	path := os.Getenv("PALETTE_TIMINGS")
	if path == "" {
		return
	}
	if r.Stage == "" {
		r.Stage = os.Getenv("PALETTE_TIMINGS_STAGE")
	}
	r.Host, _ = os.Hostname()
	r.CPUs = runtime.NumCPU()
	line, err := json.Marshal(r)
	if err != nil {
		log.Printf("timing: %v", err)
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Printf("timing: %v", err)
		return
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		log.Printf("timing: %v", err)
	}
}
