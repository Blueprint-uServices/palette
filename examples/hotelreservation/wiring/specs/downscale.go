package specs

import (
	"errors"
	"flag"
	"log"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette/gcm"
	"github.com/blueprint-uservices/palette/plugins/palette/opentelemetry"
	"github.com/blueprint-uservices/palette/plugins/palette/toolbox"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var ds_trace_dir_ptr = flag.String("ds_trace_dir", "", "Trace directory containing json trace files")
var ds_services_ptr = flag.Int64("ds_services", 5, "Target number of services to downscale to")
var ds_max_apis_ptr = flag.Int64("ds_max_apis", 0, "Cap on how many APIs one merged service may hold; 0 for no cap. Hotel Reservation holds about a dozen APIs across eight services, so the cap that keeps larger topologies from collapsing into one service is not needed here")
var ds_entry_service_ptr = flag.String("ds_entry_service", "unknown_service:frontend_service_process", "Service that must still exist under this name after merging, named as the topology names it")
var ds_topo_file_ptr = flag.String("ds_topo_file", "topology.json", "Name of the file to write the downscaled topology to")
var ds_causal_data_file_ptr = flag.String("ds_causal_data_file", "causal_data.csv", "Name of the file to hold parsed causal data")
var ds_causal_info_file_ptr = flag.String("ds_causal_info_file", "causal_info.json", "Name of the file to hold the model fitted against the downscaled topology")
var ds_state_data_file_ptr = flag.String("ds_state_data_file", "causal_data_states.csv", "Name of the file to hold per-state visit data")
var ds_state_info_file_ptr = flag.String("ds_state_info_file", "causal_info_states.json", "Name of the file to hold the state-level models fitted against the downscaled topology")
var ds_quantile_points_ptr = flag.Int("ds_quantile_points", 1001, "Number of quantile points to fit per node for empirical noise sampling")

var Downscale = cmdbuilder.SpecOption{
	Name:        "downscale",
	Description: "Parses traces, merges the most tightly coupled services until the target service count is reached, and fits the causal model against the downscaled topology",
	Build:       makeDownscaleSpec,
}

func makeDownscaleSpec(spec wiring.WiringSpec) ([]string, error) {
	// Downscaling adds no services to the wiring spec; the return value only
	// exists to satisfy the SpecOption signature.
	var services []string

	if *ds_trace_dir_ptr == "" {
		return services, errors.New("Trace directory not specified, set -ds_trace_dir")
	}
	if *ds_topo_file_ptr == "" {
		return services, errors.New("Output topology file not specified, set -ds_topo_file")
	}
	if *ds_services_ptr <= 0 {
		return services, errors.New("Target number of services not specified, set -ds_services")
	}

	tg := opentelemetry.NewTopologyGenerator()

	log.Println("Processing dir", *ds_trace_dir_ptr)
	err := tg.ParseTraces(*ds_trace_dir_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Finished processing dir")

	// Written from the traces before any merging. Merging moves APIs into a
	// shared service without altering what any of them did, so the same data
	// fits the downscaled topology.
	log.Println("Generating CSV file for causal data")
	err = tg.GenerateCausalData(*ds_causal_data_file_ptr)
	if err != nil {
		return services, err
	}

	log.Println("Generating topology")
	topo, err := tg.GenerateTopology()
	if err != nil {
		return services, err
	}

	err = tg.GenerateStateData(*ds_state_data_file_ptr)
	if err != nil {
		return services, err
	}

	// Read before merging, because a merge is what makes the entry service hard
	// to find afterwards. Its APIs are carried through unchanged, so they are
	// what identifies the partition that ends up holding it.
	entryAPIs := entryServiceAPIs(topo, *ds_entry_service_ptr)
	if len(entryAPIs) == 0 {
		log.Printf("WARNING: no service named %q in the topology; a merge that takes it will go unnoticed",
			*ds_entry_service_ptr)
	}

	tm, err := topology.NewTopologyModifier(topo)
	if err != nil {
		return services, err
	}
	before := len(tm.Partitions)
	if *ds_services_ptr > int64(before) {
		return services, errors.New("Target is above the number of services in the topology, nothing to downscale")
	}

	log.Printf("Downscaling from %d services to %d", before, *ds_services_ptr)
	downscaled, err := toolbox.DownscaleTopology(tm, *ds_services_ptr, *ds_max_apis_ptr)
	if err != nil {
		return services, err
	}

	if len(downscaled.Services) > int(*ds_services_ptr) {
		log.Printf("Stopped at %d services rather than %d; the remainder is disconnected",
			len(downscaled.Services), *ds_services_ptr)
	}

	if keepEntryService(tm, *ds_entry_service_ptr, entryAPIs) {
		log.Println("Restored the entry service's name on the partition that absorbed it:", *ds_entry_service_ptr)
		downscaled, err = tm.RegenerateUpdatedTopology()
		if err != nil {
			return services, err
		}
	}

	for _, service := range downscaled.Services {
		log.Printf("  %s holds %d APIs", service.Name, len(service.APIs))
	}

	err = downscaled.WriteToFile(*ds_topo_file_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Wrote downscaled topology to", *ds_topo_file_ptr)

	// Fitted against the downscaled topology, because the composite spec looks
	// its causal models up by the services of the topology it generates from.
	log.Println("Fitting causal model against the downscaled topology")
	err = gcm.FitGCM(*ds_topo_file_ptr, *ds_causal_data_file_ptr, *ds_causal_info_file_ptr, *ds_quantile_points_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Wrote fitted causal model to", *ds_causal_info_file_ptr)

	log.Println("Fitting state-level causal models against the downscaled topology")
	var fitArgs []string
	if *latent_class_hops_ptr { // process's flag, so the downscaled fit looks at the network waits whenever the full fit does
		fitArgs = append(fitArgs, "--latent_class_hops")
	}
	err = gcm.FitStateModels(*ds_topo_file_ptr, *ds_state_data_file_ptr, *ds_state_info_file_ptr, *ds_quantile_points_ptr, fitArgs...)
	if err != nil {
		return services, err
	}
	log.Println("Wrote fitted state-level models to", *ds_state_info_file_ptr)

	return services, nil
}

// entryServiceAPIs collects the ids of the APIs a service exposes.
func entryServiceAPIs(topo *topology.Topology, service string) map[string]bool {
	apis := map[string]bool{}
	for _, s := range topo.Services {
		if s.Name != service {
			continue
		}
		for _, api := range s.APIs {
			apis[api.ID] = true
		}
	}
	return apis
}

// keepEntryService restores the entry service's name on whichever partition
// absorbed it, reporting whether anything changed.
//
// A merge keeps the first partition's name and drops the second's, so an entry
// service merged as the second disappears from the topology even though its
// APIs are all still there. The composite and regen specs find the entry
// service by name, so they would then have nothing to drive the workload
// against.
func keepEntryService(tm *topology.TopologyModifier, entry string, apis map[string]bool) bool {
	if entry == "" || len(apis) == 0 {
		return false
	}
	if _, ok := tm.Partitions[entry]; ok {
		return false // survived under its own name, nothing to restore
	}
	for id, partition := range tm.Partitions {
		if !holdsAny(partition, apis) {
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

func holdsAny(partition *topology.Partition, apis map[string]bool) bool {
	for id := range partition.Vertices {
		if apis[id] {
			return true
		}
	}
	return false
}
