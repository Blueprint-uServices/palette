package specs

import (
	"errors"
	"flag"
	"log"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette/gcm"
	"github.com/blueprint-uservices/palette/plugins/palette/opentelemetry"
)

var topo_file_ptr = flag.String("topo_file", "topology.json", "Name of the topology file that will be used")
var causal_data_file_ptr = flag.String("causal_data_file", "causal_data.csv", "Name of the file to hold parsed causal data")
var causal_info_file_ptr = flag.String("causal_info_file", "causal_info.json", "Name of the file to hold fitted causal parameters")
var input_dir_ptr = flag.String("trace_dir", "", "Trace directory containing json trace files")
var quantile_points_ptr = flag.Int("quantile_points", 101, "Number of quantile points to fit per node for empirical noise sampling")

var Process = cmdbuilder.SpecOption{
	Name:        "process",
	Description: "Parses traces contained in a trace directory to exract the services and their dependencies and writes it to a topology json file",
	Build:       makeProcessSpec,
}

func makeProcessSpec(spec wiring.WiringSpec) ([]string, error) {
	var services []string

	if *input_dir_ptr == "" {
		return services, errors.New("Trace directory(s) not specified")
	}

	if *topo_file_ptr == "" {
		return services, errors.New("Output topology file not specified")
	}

	tg := opentelemetry.NewTopologyGenerator()

	err := tg.ParseTraces(*input_dir_ptr)
	log.Println("Processing dir", *input_dir_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Finished processing dir")

	log.Println("Generating CSV file for causal data")
	err = tg.GenerateCausalData(*causal_data_file_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Finished generating causal data")

	log.Println("Generating topology")
	topo, err := tg.GenerateTopology()
	if err != nil {
		return services, err
	}

	err = topo.WriteToFile(*topo_file_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Generated topology")

	log.Println("Fitting causal model")
	err = gcm.FitGCM(*topo_file_ptr, *causal_data_file_ptr, *causal_info_file_ptr, *quantile_points_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Finished fitting causal model")

	return services, nil
}
