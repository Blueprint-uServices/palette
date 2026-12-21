package specs

import (
	"flag"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var recal_tput_ptr = flag.Int("recal_tput", 40, "Recalibration: workload requests per second")
var recal_duration_ptr = flag.String("recal_duration", "4m", "Recalibration: workload duration per round")
var recal_rounds_ptr = flag.Int("recal_rounds", 5, "Recalibration: the last round (1a, 1b, 2, ..., recal_rounds)")
var recal_alpha_ptr = flag.Float64("recal_alpha", 0.5, "Recalibration: how much of each overrun a round corrects")

var Recalibrate = cmdbuilder.SpecOption{
	Name:        "recalibrate",
	Description: "The static composite with work recording, and the recalibrator that learns its corrections: run ./recalibrator/recalibrator in the output",
	Build:       makeRecalibrateSpec,
}

func makeRecalibrateSpec(spec wiring.WiringSpec) ([]string, error) {
	*composite_models_ptr, *correction_ptr, *record_work_ptr = "state", "static", true
	services, err := makeCompositeSpec(spec)
	if err != nil {
		return services, err
	}
	topo, err := topology.ParseTopology(*topo_file_ptr)
	if err != nil {
		return services, err
	}
	stateInfo, err := topology.ParseGCMStateInfo(*state_info_file_ptr)
	if err != nil {
		return services, err
	}
	const entryService = "frontend_service" // as in makeCompositeSpec
	cfg := palette.RecalibratorConfig{Entry: entryService, Targets: palette.EntryAPIs(topo, entryService),
		Tput: *recal_tput_ptr, Duration: *recal_duration_ptr, Rounds: *recal_rounds_ptr, Alpha: *recal_alpha_ptr,
		TraceLimit: 10000, SettleSeconds: 10}
	// with call_latency reported the callers add no network delay, so there is none to take off
	if *call_latency_ptr == "overhead" {
		cfg.Network, cfg.Overheads = palette.ModelNetwork(stateInfo.Overheads), stateInfo.Overheads
	}
	return append(services, palette.Recalibrator(spec, "recalibrator", cfg)), nil
}
