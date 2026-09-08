package specs

import (
	"errors"
	"flag"
	"log"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette/gcm"
	"github.com/blueprint-uservices/palette/plugins/palette/toolbox"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var ds_topo_in_ptr = flag.String("ds_topo_in", "topology_pruned.json", "Topology file to downscale, as written by the prune spec")
var ds_topo_out_ptr = flag.String("ds_topo_out", "topology_downscaled.json", "Name of the file to write the downscaled topology to")
var ds_services_ptr = flag.Int64("ds_services", 256, "Target number of services to downscale to")
var ds_max_apis_ptr = flag.Int64("ds_max_apis", 500, "Cap on how many APIs one merged service may hold; 0 for no cap. Without a cap the Uber topology collapses almost every API into a single service, which is neither a useful system nor one that compiles")
var ds_causal_data_file_ptr = flag.String("ds_causal_data_file", "causal_data.csv", "Causal data to fit the downscaled model from, as written by the process spec")
var ds_causal_info_file_ptr = flag.String("ds_causal_info_file", "causal_info_downscaled.json", "Name of the file to hold the model fitted against the downscaled topology")
var ds_quantile_points_ptr = flag.Int("ds_quantile_points", 101, "Number of quantile points to fit per node for empirical noise sampling")
var ds_fit_gcm_ptr = flag.Bool("ds_fit_gcm", true, "Fit the causal model after downscaling. Off leaves just the downscaled topology")
var ds_entry_service_ptr = flag.String("ds_entry_service", "Service53", "Service whose name the merged service keeps; merging joins names, which cannot be used as a service identity")

var Downscale = cmdbuilder.SpecOption{
	Name:        "downscale",
	Description: "Merges the most tightly coupled services in an existing topology until the target service count is reached, and writes the downscaled topology",
	Build:       makeDownscaleSpec,
}

func makeDownscaleSpec(spec wiring.WiringSpec) ([]string, error) {
	// Downscaling adds no services to the wiring spec; the return value only
	// exists to satisfy the SpecOption signature.
	var services []string

	if *ds_topo_in_ptr == "" {
		return services, errors.New("Input topology file not specified, set -ds_topo_in")
	}
	if *ds_topo_out_ptr == "" {
		return services, errors.New("Output topology file not specified, set -ds_topo_out")
	}
	if *ds_services_ptr <= 0 {
		return services, errors.New("Target number of services not specified, set -ds_services")
	}

	log.Println("Parsing topology from", *ds_topo_in_ptr)
	topo, err := topology.ParseTopology(*ds_topo_in_ptr)
	if err != nil {
		return services, err
	}

	tm, err := topology.NewTopologyModifier(topo)
	if err != nil {
		return services, err
	}
	before := len(tm.Partitions)
	if *ds_services_ptr > int64(before) {
		return services, errors.New("Target is above the number of services in the topology, nothing to downscale")
	}

	log.Printf("Downscaling from %d services to %d, capping a merged service at %d APIs",
		before, *ds_services_ptr, *ds_max_apis_ptr)
	downscaled, err := toolbox.DownscaleTopology(tm, *ds_services_ptr, *ds_max_apis_ptr)
	if err != nil {
		return services, err
	}

	if len(downscaled.Services) > int(*ds_services_ptr) {
		log.Printf("Stopped at %d services rather than %d; either the remainder is disconnected or the %d-API cap admits no further merge",
			len(downscaled.Services), *ds_services_ptr, *ds_max_apis_ptr)
	}

	if renameMergedPartition(tm, *ds_entry_service_ptr) {
		log.Println("Renamed the merged service to", *ds_entry_service_ptr)
		downscaled, err = tm.RegenerateUpdatedTopology()
		if err != nil {
			return services, err
		}
	} else {
		log.Printf("WARNING: no partition absorbed %q, so one service still carries a joined name; set -ds_entry_service",
			*ds_entry_service_ptr)
	}

	for _, service := range downscaled.Services {
		log.Printf("  %s holds %d APIs", service.Name, len(service.APIs))
	}

	err = downscaled.WriteToFile(*ds_topo_out_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Wrote downscaled topology to", *ds_topo_out_ptr)

	if !*ds_fit_gcm_ptr {
		log.Println("Skipping causal model fit, -ds_fit_gcm is off")
		return services, nil
	}

	// Fitted against the downscaled topology but from the causal data the
	// process spec already wrote: merging moves APIs into a shared service
	// without altering what any of them did, so every column the fit needs is
	// there and nothing has to be re-derived from the traces.
	//
	// A separate file, because the composite spec has to be given a model whose
	// nodes are named after the topology it is generating from.
	log.Println("Fitting causal model against the downscaled topology")
	err = gcm.FitGCM(*ds_topo_out_ptr, *ds_causal_data_file_ptr, *ds_causal_info_file_ptr, *ds_quantile_points_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Wrote fitted causal model to", *ds_causal_info_file_ptr)

	return services, nil
}

// renameMergedPartition restores the entry service's name on whichever partition
// absorbed it, reporting whether anything changed
func renameMergedPartition(tm *topology.TopologyModifier, entry string) bool {
	if entry == "" {
		return false
	}
	for id, partition := range tm.Partitions {
		if id == entry || !strings.Contains(id, entry) {
			continue
		}
		delete(tm.Partitions, id)
		partition.Id = entry
		for _, vertex := range partition.Vertices {
			vertex.Partition = entry
		}
		tm.Partitions[entry] = partition
		return true
	}
	return false
}
