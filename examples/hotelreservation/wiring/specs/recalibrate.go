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
var recal_alpha_ptr = flag.Float64("recal_alpha", 0.5, "Recalibration: damping of each nudge")

var Recalibrate = cmdbuilder.SpecOption{
	Name:        "recalibrate",
	Description: "The static composite (state models, recording on) and the recalibrator that learns its params: run ./recalibrator/recalibrator in the output",
	Build:       makeRecalibrateSpec,
}

func makeRecalibrateSpec(spec wiring.WiringSpec) ([]string, error) {
	// the composite the recalibrator learns params for: state models, static correction, recording on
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
		Limit: 10000, Settle: 10, Network: palette.ModelNetwork(stateInfo.Overheads, stateInfo.SlowShare),
		Overheads: stateInfo.Overheads, SlowShare: stateInfo.SlowShare}
	return append(services, palette.Recalibrator(spec, "recalibrator", cfg)), nil
}
