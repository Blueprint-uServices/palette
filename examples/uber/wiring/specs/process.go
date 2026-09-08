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
var causal_data_file_ptr = flag.String("causal_data_file", "causal_data.csv", "Name of the file to hold parsed causal data")
var causal_info_file_ptr = flag.String("causal_info_file", "causal_info.json", "Name of the file to hold fitted causal parameters")
var quantile_points_ptr = flag.Int("quantile_points", 101, "Number of quantile points to fit per node for empirical noise sampling")
var fit_gcm_ptr = flag.Bool("fit_gcm", true, "Fit the causal model after parsing. Off skips it, leaving just the topology and the causal data")
var detect_clients_ptr = flag.Bool("detect_client_spans", false, "Identify the client half of each remote call and collapse it into the callee. Off for the Uber traces: they instrument internal operations, so a nested same-service span is ordinary nesting and cannot be told from a client stub structurally")
var diagnose_ptr = flag.Bool("diagnose", false, "Report which trace in which file shows each situation the model cannot represent exactly: repeated calls, self calls, stranded client spans, malformed spans, dropped traces and long spans")
var diagnose_examples_ptr = flag.Int("diagnose_examples", 20, "How many examples of each situation to log before only counting them")
var long_span_ms_ptr = flag.Uint64("long_span_ms", 5000, "Report spans longer than this, in milliseconds; 0 disables the check")
var max_incomplete_ptr = flag.Float64("max_incomplete", 0.05, "Share of traces that may be dropped as incomplete before parsing gives up. Real traces make calls conditionally, so a leaf where the same operation calls out elsewhere is often a branch not taken rather than a lost span; raise this when that is the case")

var Process = cmdbuilder.SpecOption{
	Name:        "process",
	Description: "Parses trace directories containing json trace files to extract the services and their dependencies and writes it to a topology json file",
	Build:       makeProcessSpec,
}

func makeProcessSpec(spec wiring.WiringSpec) ([]string, error) {
	// We will never add services to the spec in the process step. THis is just to adhere to the syntax.
	var services []string

	if *input_files_ptr == "" {
		return services, errors.New("Trace directory(s) not specified")
	}

	if *topo_file_ptr == "" {
		return services, errors.New("Output topology file not specified")
	}

	tg := opentelemetry.NewTopologyGenerator()

	tg.QualifyAPINames = true
	tg.DetectClientSpans = *detect_clients_ptr
	tg.MaxIncompleteShare = *max_incomplete_ptr

	if *diagnose_ptr {
		d := opentelemetry.NewTraceDiagnostics()
		d.PerScenario = *diagnose_examples_ptr
		d.LongSpanUs = *long_span_ms_ptr * 1000
		tg.Diagnostics = d
	}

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

	// The causal data and the fitted model are what the composite spec needs on
	// top of the topology. Written from the same parse, so the columns and the
	// topology's API names cannot disagree.
	log.Println("Generating CSV file for causal data")
	err = tg.GenerateCausalData(*causal_data_file_ptr)
	if err != nil {
		return services, err
	}

	if !*fit_gcm_ptr {
		log.Println("Skipping causal model fit, -fit_gcm is off")
		return services, nil
	}

	log.Println("Fitting causal model")
	err = gcm.FitGCM(*topo_file_ptr, *causal_data_file_ptr, *causal_info_file_ptr, *quantile_points_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Finished fitting causal model")

	return services, nil
}
