package specs

import (
	"errors"
	"flag"
	"log"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette/opentelemetry"
)

var topo_file_ptr = flag.String("topo_file", "topology.json", "Name of the topology file that will be used")
var input_files_ptr = flag.String("trace_dirs", "", "Comma-separated trace directories containing json trace files")
var filter_report_file_ptr = flag.String("filter_report_file", "trace_filter.json", "Name of the file to hold the ids of traces excluded from modelling")
var max_filtered_share_ptr = flag.Float64("max_filtered_share", 0.05, "Share of traces that may be filtered out before parsing gives up")
var skew_overlap_us_ptr = flag.Uint64("skew_overlap_us", 1000, "CRISP sibling-overlap threshold in µs: siblings overlapping by less than this are taken as sequential. 0 disables it")

var Process = cmdbuilder.SpecOption{
	Name:        "process",
	Description: "Parses trace directories containing json trace files into a topology json file, with each database and cache call recorded as a storage site. Writes no causal data and fits no model: the default spec generates code from the topology alone",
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

	for _, d := range strings.Split(*input_files_ptr, ",") {
		log.Println("Processing dir", d)
		if err := tg.ParseTraces(d); err != nil {
			return services, err
		}
	}

	topo, err := tg.GenerateTopology()
	if err != nil {
		return services, err
	}

	log.Println("Writing trace filter report")
	if err := tg.WriteFilterReport(*filter_report_file_ptr); err != nil {
		return services, err
	}

	log.Println("Writing topology to", *topo_file_ptr)
	if err := topo.WriteToFile(*topo_file_ptr); err != nil {
		return services, err
	}

	return services, nil
}
