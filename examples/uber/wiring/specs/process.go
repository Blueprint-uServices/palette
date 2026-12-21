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

var topo_file_ptr = flag.String("topo_file", "topology.json", "Name of the topology file that will be used")
var input_files_ptr = flag.String("trace_dirs", "", "Comma-separated trace directories containing json trace files")
var filter_report_file_ptr = flag.String("filter_report_file", "trace_filter.json", "Name of the file to hold the ids of traces excluded from modelling")
var max_filtered_share_ptr = flag.Float64("max_filtered_share", 0.05, "Share of traces that may be filtered out before parsing gives up")
var causal_data_file_ptr = flag.String("causal_data_file", "causal_data.csv", "Name of the file to hold parsed causal data")
var causal_info_file_ptr = flag.String("causal_info_file", "causal_info.json", "Name of the file to hold fitted causal parameters")
var quantile_points_ptr = flag.Int("quantile_points", 101, "Number of quantile points to fit per node for empirical noise sampling")
var fit_gcm_ptr = flag.Bool("fit_gcm", true, "Fit the causal model after parsing. Off skips it, leaving just the topology and the causal data")
var latent_class_ptr = flag.Bool("latent_class", true, "Look for requests that are slow throughout (the latent class) when fitting; off fits without it")
var skew_overlap_us_ptr = flag.Uint64("skew_overlap_us", 1000, "CRISP sibling-overlap threshold in µs: siblings overlapping by less than this are taken as sequential. 0 disables it")

var Process = cmdbuilder.SpecOption{
	Name:        "process",
	Description: "Parses trace directories containing json trace files to extract the services and their dependencies and writes it to a topology json file",
	Build:       makeProcessSpec,
}

func makeProcessSpec(spec wiring.WiringSpec) ([]string, error) {
	// Exists only to satisfy the SpecOption signature
	var services []string

	if *input_files_ptr == "" {
		return services, errors.New("Trace directory(s) not specified")
	}

	if *topo_file_ptr == "" {
		return services, errors.New("Output topology file not specified")
	}

	tg := opentelemetry.NewTopologyGenerator()
	tg.MaxFilteredShare = *max_filtered_share_ptr
	tg.SkewOverlapUs = *skew_overlap_us_ptr

	dirs := strings.Split(*input_files_ptr, ",")
	log.Println(dirs)
	for _, d := range dirs {
		log.Println("Processing dir", d)
		err := tg.ParseTraces(d)
		if err != nil {
			return services, err
		}
		log.Println("FInished processing dir")
	}

	topo, err := tg.GenerateTopology()

	if err != nil {
		return services, err
	}

	// Which traces were left out, by id, so a comparison against the generated
	// system can leave out the same ones. A model fitted on part of a dump is not
	// comparable against a baseline distribution drawn from all of it.
	log.Println("Writing trace filter report")
	err = tg.WriteFilterReport(*filter_report_file_ptr)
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

	err = tg.GenerateStateData(*causal_data_file_ptr)
	if err != nil {
		return services, err
	}

	if !*fit_gcm_ptr {
		log.Println("Skipping causal model fit, -fit_gcm is off")
		return services, nil
	}

	log.Println("Fitting causal model")
	err = gcm.FitStateModels(*topo_file_ptr, *causal_data_file_ptr, *causal_info_file_ptr, *quantile_points_ptr, fitSwitches()...)
	if err != nil {
		return services, err
	}
	log.Println("Finished fitting causal model")

	return services, nil
}

// fitSwitches turns off in the fit what the composite flags turn off.
func fitSwitches() []string {
	var args []string
	for _, s := range []struct {
		name string
		on   bool
	}{{"chain_transitions", *chain_transitions_ptr}, {"chain_execs", *chain_execs_ptr}, {"latent_class", *latent_class_ptr}} {
		if !s.on {
			args = append(args, "--no-"+s.name)
		}
	}
	return args
}
