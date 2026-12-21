package specs

import (
	"flag"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var recal_tput_ptr = flag.Int("recal_tput", 5, "Recalibration: workload requests per second")
var recal_duration_ptr = flag.String("recal_duration", "5m", "Recalibration: workload duration per round")
var recal_rounds_ptr = flag.Int("recal_rounds", 5, "Recalibration: the last round (1a, 1b, 2, ..., recal_rounds)")
var recal_alpha_ptr = flag.Float64("recal_alpha", 0.5, "Recalibration: how much of each overrun a round corrects")
var recal_targets_ptr = flag.String("recal_targets", "", "Recalibration: comma-separated entry APIs the workload drives; empty drives all of -entry_service's")

var Recalibrate = cmdbuilder.SpecOption{
	Name:        "recalibrate",
	Description: "The static composite with work recording, and the recalibrator that learns its corrections: run ./recalibrator/recalibrator in the output",
	Build:       makeRecalibrateSpec,
}

func makeRecalibrateSpec(spec wiring.WiringSpec) ([]string, error) {
	*correction_ptr, *record_work_ptr = "static", true
	services, err := makeCompositeSpec(spec)
	if err != nil {
		return services, err
	}
	stateInfo, err := topology.ParseGCMStateInfo(*causal_info_file_ptr)
	if err != nil {
		return services, err
	}
	targets := strings.Split(*recal_targets_ptr, ",")
	if *recal_targets_ptr == "" {
		topo, err := topology.ParseTopology(*topo_file_ptr)
		if err != nil {
			return services, err
		}
		targets = palette.EntryAPIs(topo, strings.ToLower(*entry_service_ptr))
	}
	cfg := palette.RecalibratorConfig{Entry: *entry_service_ptr, Targets: targets,
		Tput: *recal_tput_ptr, Duration: *recal_duration_ptr, Rounds: *recal_rounds_ptr, Alpha: *recal_alpha_ptr,
		TraceLimit: 10000, SettleSeconds: 10}
	// with call_latency reported the callers add no network delay, so there is none to take off
	if *call_latency_ptr == "overhead" {
		cfg.Network, cfg.Overheads = palette.ModelNetwork(stateInfo.Overheads), stateInfo.Overheads
	}
	return append(services, palette.Recalibrator(spec, "recalibrator", cfg)), nil
}
