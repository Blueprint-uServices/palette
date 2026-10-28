package specs

import (
	"errors"
	"flag"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette/gcm"
	"github.com/blueprint-uservices/palette/plugins/palette/opentelemetry"
	"github.com/blueprint-uservices/palette/plugins/palette/toolbox"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"log"
)

var topo_file_ptr_ = flag.String("topo_file_", "topology.json", "Name of the topology file that will be used")
var causal_data_file_ptr_ = flag.String("causal_data_file_", "causal_data.csv", "Name of the file to hold parsed causal data")
var causal_info_file_ptr_ = flag.String("causal_info_file_", "causal_info.json", "Name of the file to hold fitted causal parameters")
var input_dir_ptr_ = flag.String("trace_dir_", "", "Trace directory containing json trace files")
var ds_services_ptr_ = flag.Int64("ds_services_", 1, "Target number of services to downscale to")
var ds_max_apis_ptr_ = flag.Int64("ds_max_apis_", 0, "Cap on how many APIs one merged service may hold; 0 for no cap. Apollo has four services and a handful of APIs, so the cap that keeps larger topologies from collapsing into one service is not needed here")
var state_data_file_ptr_ = flag.String("state_data_file_", "causal_data_states.csv", "Name of the file to hold per-state visit data")
var state_info_file_ptr_ = flag.String("state_info_file_", "causal_info_states.json", "Name of the file to hold the state-level models fitted against the downscaled topology")
var ds_quantile_points_ptr_ = flag.Int("ds_quantile_points_", 101, "Number of quantile points to fit per node for empirical noise sampling")

var Downscale = cmdbuilder.SpecOption{
	Name:        "downscale",
	Description: "Parses traces contained in a trace directory to exract the services and their dependencies and writes it to a topology json file",
	Build:       makeDownscaleSpec,
}

func makeDownscaleSpec(spec wiring.WiringSpec) ([]string, error) {
	var services []string

	if *input_dir_ptr_ == "" {
		return services, errors.New("Trace directory(s) not specified")
	}

	if *topo_file_ptr_ == "" {
		return services, errors.New("Output topology file not specified")
	}

	tg := opentelemetry.NewTopologyGenerator()

	err := tg.ParseTraces(*input_dir_ptr_)
	log.Println("Processing dir", *input_dir_ptr_)
	if err != nil {
		return services, err
	}
	log.Println("Finished processing dir")

	log.Println("Generating CSV file for causal data")
	err = tg.GenerateCausalData(*causal_data_file_ptr_)
	if err != nil {
		return services, err
	}
	log.Println("Finished generating causal data")

	log.Println("Generating topology")
	topo, err := tg.GenerateTopology()
	if err != nil {
		return services, err
	}

	// After GenerateTopology, which drops sparse states the file must not hold.
	err = tg.GenerateStateData(*state_data_file_ptr_)
	if err != nil {
		return services, err
	}

	tm, err := topology.NewTopologyModifier(topo)
	if err != nil {
		return services, err
	}

	new_topo, err := toolbox.DownscaleTopology(tm, *ds_services_ptr_, *ds_max_apis_ptr_)
	if err != nil {
		return services, err
	}

	err = new_topo.WriteToFile(*topo_file_ptr_)
	if err != nil {
		return services, err
	}
	log.Println("Generated topology")

	log.Println("Fitting causal model")
	err = gcm.FitGCM(*topo_file_ptr_, *causal_data_file_ptr_, *causal_info_file_ptr_, *ds_quantile_points_ptr_)
	if err != nil {
		return services, err
	}
	log.Println("Finished fitting causal model")

	// Against the downscaled topology, so each API maps to its merged service.
	log.Println("Fitting state-level causal models")
	err = gcm.FitStateModels(*topo_file_ptr_, *state_data_file_ptr_, *state_info_file_ptr_, *ds_quantile_points_ptr_)
	if err != nil {
		return services, err
	}
	log.Println("Finished fitting state-level causal models")

	return services, nil
}
