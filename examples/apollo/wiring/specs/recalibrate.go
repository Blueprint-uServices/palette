package specs

import (
	"flag"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var recal_tput_ptr = flag.Int("recal_tput", 40, "Recalibration: workload requests per second")
var recal_duration_ptr = flag.String("recal_duration", "1m", "Recalibration: workload duration per round")
var recal_rounds_ptr = flag.Int("recal_rounds", 3, "Recalibration: the last round (1a, 1b, 2, ..., recal_rounds)")
var recal_alpha_ptr = flag.Float64("recal_alpha", 0.5, "Recalibration: damping of each nudge")
var recal_windows_ptr = flag.String("recal_windows", "per_target", "Recalibration: per_target (one window per API at -recal_tput, as Apollo's experiments run) or shared (one window, the APIs in equal shares)")
var recal_sample_ptr = flag.Float64("recal_sample", 1, "Recalibration: share of requests traced (OTEL_TRACES_SAMPLER_ARG); 1 traces every request")

var Recalibrate = cmdbuilder.SpecOption{
	Name:        "recalibrate",
	Description: "The static composite (state models, recording on) and the recalibrator that learns its params: run ./recalibrator/recalibrator in the output",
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
	if !*composite_level_ptr {
		stateInfo.SlowShare = 0 // as the composite it recalibrates
	}
	const entryService = "servicea"
	cfg := palette.RecalibratorConfig{Entry: entryService, Targets: palette.EntryAPIs(topo, entryService),
		Tput: *recal_tput_ptr, Duration: *recal_duration_ptr, Rounds: *recal_rounds_ptr, Alpha: *recal_alpha_ptr,
		Limit: 10000, Settle: 10, Windows: *recal_windows_ptr, Sample: *recal_sample_ptr, Network: palette.ModelNetwork(stateInfo.Overheads, stateInfo.SlowShare),
		Overheads: stateInfo.Overheads, SlowShare: stateInfo.SlowShare}
	return append(services, palette.Recalibrator(spec, "recalibrator", cfg)), nil
}
