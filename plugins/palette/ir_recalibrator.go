package palette

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/ir"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"golang.org/x/exp/slog"
)

//go:embed recalibrator/driver/main.go recalibrator/recalibrate.py
var recalibratorFiles embed.FS

// RecalibratorConfig is written to the recalibrator's config.json. The recalibrator's flags override
// Tput, Duration, Rounds, Load and TraceShare.
type RecalibratorConfig struct {
	Entry         string   `json:"entry"`          // the service the workload sends requests to; Jaeger is asked for traces by its name
	Targets       []string `json:"targets"`        // the entry service's APIs the workload drives
	Tput          int      `json:"tput"`           // workload requests per second
	Duration      string   `json:"duration"`       // how long each round's workload runs, e.g. 5m
	Rounds        int      `json:"rounds"`         // the last round to run, counting 1a and 1b as round 1
	Alpha         float64  `json:"alpha"`          // how much of each overrun a round corrects, between 0 and 1
	TraceLimit    int      `json:"trace_limit"`    // the most traces fetched from Jaeger per round; reaching it stops the run
	SettleSeconds int      `json:"settle_seconds"` // seconds to wait after the workload so the last spans reach Jaeger
	Load          string   `json:"load"`           // shared drives all targets at once in equal shares, per_target one after another at the full rate
	TraceShare    float64  `json:"trace_share"`    // the share of requests traced; 0 or 1 traces every request
	// The model's median network delay per callee, which the recalibrator takes off each real hop so a
	// callee is not blamed for network time. Empty when the composite's callers add no network delay
	// (call_latency reported).
	Network map[string]ClassNetwork `json:"network"`
	// The fit's network tables, for recalibrate.py's quantile mode. Empty under the same condition as Network.
	Overheads []topology.GCMNetworkOverheadInfo `json:"overheads"`
}

// ClassNetwork is a callee's median network delay in the model, by the request's class.
type ClassNetwork struct {
	Fast float64 `json:"fast"`
	Slow float64 `json:"slow"`
}

type recalibrator struct {
	ir.ArtifactGenerator
	name string
	cfg  RecalibratorConfig
}

func (r *recalibrator) Name() string { return r.name }

func (r *recalibrator) String() string { return r.name + " = Recalibrator()" }

func (r *recalibrator) GenerateArtifacts(dir string) error {
	for src, dst := range map[string]string{"recalibrator/driver/main.go": "main.go", "recalibrator/recalibrate.py": "recalibrate.py"} {
		data, err := recalibratorFiles.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, dst), data, 0644); err != nil {
			return err
		}
	}
	cfg, err := json.MarshalIndent(r.cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), cfg, 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module recalibrator\n\ngo 1.22\n"), 0644); err != nil {
		return err
	}
	cmd := exec.Command("go", "build", "-C", dir, "-o", "recalibrator")
	cmd.Env = append(os.Environ(), "GOWORK=off") // it is its own module, even inside a workspace's tree
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	slog.Info(fmt.Sprintf("go build -C %s -o recalibrator", dir))
	if err := cmd.Run(); err != nil {
		slog.Error(out.String())
		return err
	}
	return nil
}

// Recalibrator adds the program that recalibrates the static composite it is built with. The returned
// name goes among the spec's nodes.
func Recalibrator(spec wiring.WiringSpec, name string, cfg RecalibratorConfig) string {
	spec.Define(name, &recalibrator{}, func(namespace wiring.Namespace) (ir.IRNode, error) {
		return &recalibrator{name: name, cfg: cfg}, nil
	})
	return name
}

// ModelNetwork uses medians because the recalibrator corrects median overruns, and a mean would charge
// the network's long tail to every call.
func ModelNetwork(overheads []topology.GCMNetworkOverheadInfo) map[string]ClassNetwork {
	network := map[string]ClassNetwork{}
	for _, o := range overheads {
		if len(o.Quantiles) < 2 {
			continue
		}
		n := ClassNetwork{Fast: tableMedian(o.Quantiles)}
		n.Slow = n.Fast
		if len(o.SlowQuantiles) >= 2 {
			n.Slow = tableMedian(o.SlowQuantiles)
		}
		network[o.Name] = n
	}
	return network
}

// tableMedian matches gcm's sampleQuantiles, which draws a uniform position along the table.
func tableMedian(q []float64) float64 {
	middle := float64(len(q)-1) / 2
	below := int(middle)
	if below == len(q)-1 {
		return q[below]
	}
	return q[below] + (middle-float64(below))*(q[below+1]-q[below])
}

// A downscaled entry service also holds APIs that other APIs call, and only the ones no API calls are
// entry points the workload can drive.
func EntryAPIs(topo *topology.Topology, entryService string) []string {
	called := map[string]bool{}
	for _, s := range topo.Services {
		for _, a := range s.APIs {
			for _, o := range a.Outcalls {
				called[o.ID] = true
			}
		}
	}
	var apis []string
	for _, s := range topo.Services {
		if getSanitizedServiceName(s.Name) == entryService {
			for _, a := range s.APIs {
				if !called[a.ID] {
					apis = append(apis, a.Name)
				}
			}
		}
	}
	return apis
}
