package palette

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/ir"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"golang.org/x/exp/slog"
)

//go:embed recalibrator/driver/main.go recalibrator/recalibrate.py
var recalibratorFiles embed.FS

// RecalibratorConfig is what the generated recalibrator needs to know about the system it
// recalibrates (recalibrator/driver/main.go reads it from config.json).
type RecalibratorConfig struct {
	Entry    string             `json:"entry"`
	Targets  []string           `json:"targets"`
	Tput     int                `json:"tput"`
	Duration string             `json:"duration"`
	Rounds   int                `json:"rounds"`
	Alpha    float64            `json:"alpha"`
	Limit    int                `json:"limit"`
	Settle   int                `json:"settle"`
	Windows  string             `json:"windows"` // shared (one window, targets in equal shares) or per_target (one window each, at the full rate)
	Sample   float64            `json:"sample"`  // share of requests traced; 0 or 1 traces every request
	Network  map[string]float64 `json:"network"` // the model's median network per callee (µs): the hop recalibrate.py expects
	// the fit's network tables and slow share, as the composite samples them: recalibrate.py --stat quantile draws from them
	Overheads []topology.GCMNetworkOverheadInfo `json:"overheads"`
	SlowShare float64                           `json:"slow_share"`
}

// recalibrator generates, next to a static composite built with -record_work, the program that
// recalibrates it: recalibrator/recalibrator, its config.json and recalibrate.py.
type recalibrator struct {
	ir.ArtifactGenerator
	name string
	cfg  RecalibratorConfig
}

// Implements [ir.IRNode]
func (r *recalibrator) Name() string { return r.name }

// Implements [ir.IRNode]
func (r *recalibrator) String() string { return r.name + " = Recalibrator()" }

// Implements [ir.ArtifactGenerator]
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
	cmd.Env = append(os.Environ(), "GOWORK=off") // its own module, also inside a workspace's tree
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	slog.Info(fmt.Sprintf("go build -C %s -o recalibrator", dir))
	if err := cmd.Run(); err != nil {
		slog.Error(out.String())
		return err
	}
	return nil
}

// Recalibrator adds to the spec the program that recalibrates the static composite it is part of
// (static correction, -record_work); returns the node's name, to be listed among the spec's nodes.
func Recalibrator(spec wiring.WiringSpec, name string, cfg RecalibratorConfig) string {
	spec.Define(name, &recalibrator{}, func(namespace wiring.Namespace) (ir.IRNode, error) {
		return &recalibrator{name: name, cfg: cfg}, nil
	})
	return name
}

// ModelNetwork is the model's median network per callee (µs): the median of what gcm.SampleOverheadIn
// draws, over its fast and slow tables by the share of slow requests. recalibrate.py takes it off each hop
// before the median own diff, and a mean there would count the network's long tail against every call.
func ModelNetwork(overheads []topology.GCMNetworkOverheadInfo, slowShare float64) map[string]float64 {
	net := map[string]float64{}
	for _, o := range overheads {
		if len(o.Quantiles) < 2 {
			continue
		}
		share := slowShare
		if len(o.SlowQuantiles) < 2 {
			share = 0
		}
		cdf := func(x float64) float64 {
			return (1-share)*tableCDF(o.Quantiles, x) + share*tableCDF(o.SlowQuantiles, x)
		}
		lo, hi := o.Quantiles[0], o.Quantiles[len(o.Quantiles)-1]
		if share > 0 {
			lo, hi = min(lo, o.SlowQuantiles[0]), max(hi, o.SlowQuantiles[len(o.SlowQuantiles)-1])
		}
		for range 60 {
			if mid := (lo + hi) / 2; cdf(mid) < 0.5 {
				lo = mid
			} else {
				hi = mid
			}
		}
		net[o.Name] = (lo + hi) / 2
	}
	return net
}

// tableCDF is P(draw <= x) for gcm's sampleQuantiles: a uniform position along the table, linear in between.
func tableCDF(q []float64, x float64) float64 {
	if len(q) < 2 || x <= q[0] {
		return 0
	}
	if x >= q[len(q)-1] {
		return 1
	}
	i := sort.SearchFloat64s(q, x) // q[i-1] < x <= q[i]
	frac := 0.0
	if q[i] > q[i-1] {
		frac = (x - q[i-1]) / (q[i] - q[i-1])
	}
	return (float64(i-1) + frac) / float64(len(q)-1)
}

// EntryAPIs are the APIs of the topology's service that generates as entryService: the workload's targets.
func EntryAPIs(topo *topology.Topology, entryService string) []string {
	var apis []string
	for _, s := range topo.Services {
		if getSanitizedServiceName(s.Name) == entryService {
			for _, a := range s.APIs {
				apis = append(apis, a.Name)
			}
		}
	}
	return apis
}
