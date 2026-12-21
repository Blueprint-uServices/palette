package specs

import (
	"errors"
	"flag"
	"log"
	"os"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette/gcm"
	"github.com/blueprint-uservices/palette/plugins/palette/opentelemetry"
)

var topo_file_ptr = flag.String("topo_file", "topology.json", "File to write the topology to, which composite reads")
var input_files_ptr = flag.String("trace_dirs", "", "Comma-separated folders of Jaeger JSON trace files")
var max_filtered_share_ptr = flag.Float64("max_filtered_share", 0.05, "Largest share of traces that may be left out as incomplete before process stops")
var model_file_ptr = flag.String("model_file", "causal_info.json", "File to write the learned model to, which composite reads")

var Process = cmdbuilder.SpecOption{
	Name:        "process",
	Description: "Reads the traces in -trace_dirs, works out the services, their APIs and how they call each other, and learns how long each part takes. Writes the topology to -topo_file and the model to -model_file",
	Build:       makeProcessSpec,
}

func makeProcessSpec(spec wiring.WiringSpec) ([]string, error) {
	// Exists only to satisfy the SpecOption signature
	var services []string

	if *input_files_ptr == "" {
		return services, errors.New("Trace folders not specified, set -trace_dirs")
	}

	if *topo_file_ptr == "" {
		return services, errors.New("Topology file not specified, set -topo_file")
	}

	tg := opentelemetry.NewTopologyGenerator()
	tg.MaxFilteredShare = *max_filtered_share_ptr
	tg.SkewOverlapUs = 1000

	dirs := strings.Split(*input_files_ptr, ",")
	for _, d := range dirs {
		log.Println("Processing dir", d)
		err := tg.ParseTraces(d)
		if err != nil {
			return services, err
		}
		log.Println("Finished processing dir")
	}

	topo, err := tg.GenerateTopology()

	if err != nil {
		return services, err
	}

	// Which traces were left out, by id, so a comparison against the generated
	// system can leave out the same ones. A model fitted on part of a dump is not
	// comparable against a baseline distribution drawn from all of it.
	log.Println("Writing trace filter report")
	err = tg.WriteFilterReport("trace_filter.json")
	if err != nil {
		return services, err
	}

	log.Println("Writing topology to file")
	topo_file := *topo_file_ptr

	err = topo.WriteToFile(topo_file)
	if err != nil {
		return services, err
	}

	log.Println("Storing collected latencies for future analyses")
	dirname := "./latencies"
	err = os.MkdirAll(dirname, 0777)
	if err != nil {
		return services, err
	}

	err = tg.WriteCollectedDurations(dirname)
	if err != nil {
		return services, err
	}

	err = tg.GenerateStateData("causal_data.csv")
	if err != nil {
		return services, err
	}

	log.Println("Fitting the model")
	err = gcm.FitStateModels(*topo_file_ptr, "causal_data.csv", *model_file_ptr, 101)
	if err != nil {
		return services, err
	}
	log.Println("Finished fitting the model")

	return services, nil
}
