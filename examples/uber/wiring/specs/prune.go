package specs

import (
	"errors"
	"flag"
	"fmt"
	"github.com/blueprint-uservices/palette/plugins/palette/timing"
	"log"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var pr_topo_in_ptr = flag.String("pr_topo_in", "topology.json", "Topology file to prune, as written by the process spec")
var pr_topo_out_ptr = flag.String("pr_topo_out", "topology_pruned.json", "Name of the file to write the pruned topology to")
var pr_entry_service_ptr = flag.String("pr_entry_service", "Service53", "Service to keep, along with everything its APIs can reach")

var Prune = cmdbuilder.SpecOption{
	Name:        "prune",
	Description: "Keeps the entry service and every API reachable from it, discarding the rest of the topology",
	Build:       makePruneSpec,
}

// Prune to a call graph reachable from one entry point
func makePruneSpec(spec wiring.WiringSpec) ([]string, error) {
	defer timing.Start("topology", "prune")(nil)
	// Exists only to satisfy the SpecOption signature.
	var services []string

	if *pr_topo_in_ptr == "" {
		return services, errors.New("Input topology file not specified, set -pr_topo_in")
	}
	if *pr_topo_out_ptr == "" {
		return services, errors.New("Output topology file not specified, set -pr_topo_out")
	}
	if *pr_entry_service_ptr == "" {
		return services, errors.New("Entry service not specified, set -pr_entry_service")
	}

	log.Println("Parsing topology from", *pr_topo_in_ptr)
	topo, err := topology.ParseTopology(*pr_topo_in_ptr)
	if err != nil {
		return services, err
	}

	reachable, err := reachableAPIs(topo, *pr_entry_service_ptr)
	if err != nil {
		return services, err
	}

	pruned := &topology.Topology{}
	for _, service := range topo.Services {
		kept := []topology.API{}
		for _, api := range service.APIs {
			if reachable[apiKey(service.Name, api.ID)] {
				kept = append(kept, api)
			}
		}
		// A service none of whose APIs are reachable disappears entirely.
		if len(kept) == 0 {
			continue
		}
		pruned.Services = append(pruned.Services, topology.Service{Name: service.Name, APIs: kept})
	}

	apisBefore := 0
	for _, service := range topo.Services {
		apisBefore += len(service.APIs)
	}
	apisAfter := 0
	for _, service := range pruned.Services {
		apisAfter += len(service.APIs)
	}
	log.Printf("Reachable from %s: %d of %d services, %d of %d APIs",
		*pr_entry_service_ptr, len(pruned.Services), len(topo.Services), apisAfter, apisBefore)

	err = pruned.WriteToFile(*pr_topo_out_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Wrote pruned topology to", *pr_topo_out_ptr)

	return services, nil
}

func apiKey(service string, api string) string {
	return service + "\x00" + api
}

func reachableAPIs(topo *topology.Topology, entry string) (map[string]bool, error) {
	var roots []string
	for _, service := range topo.Services {
		if service.Name != entry {
			continue
		}
		for _, api := range service.APIs {
			roots = append(roots, apiKey(service.Name, api.ID))
		}
	}
	if len(roots) == 0 {
		return nil, fmt.Errorf("entry service %q is not in the topology, or has no APIs", entry)
	}

	outcalls := make(map[string][]string)
	for _, service := range topo.Services {
		for _, api := range service.APIs {
			key := apiKey(service.Name, api.ID)
			for _, outcall := range api.Outcalls {
				outcalls[key] = append(outcalls[key], apiKey(outcall.ServiceName, outcall.APIName))
			}
		}
	}

	reachable := make(map[string]bool, len(roots))
	stack := make([]string, 0, len(roots))
	for _, id := range roots {
		if !reachable[id] {
			reachable[id] = true
			stack = append(stack, id)
		}
	}

	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, next := range outcalls[id] {
			if !reachable[next] {
				reachable[next] = true
				stack = append(stack, next)
			}
		}
	}
	return reachable, nil
}
