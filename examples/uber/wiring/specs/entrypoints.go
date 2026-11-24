package specs

import (
	"encoding/json"
	"errors"
	"flag"
	"log"
	"os"
	"slices"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var ep_topo_in_ptr = flag.String("ep_topo_in", "topology.json", "Topology file to look for entry points in, as written by the process spec")
var ep_out_ptr = flag.String("ep_out", "entrypoints.json", "Name of the file to write the entry points and their call trees to")

var Entrypoints = cmdbuilder.SpecOption{
	Name:        "entrypoints",
	Description: "Lists the services with an API no other API calls, and what each reaches, to choose the prune spec's -pr_entry_service from",
	Build:       makeEntrypointsSpec,
}

type rootAPI struct {
	API   string `json:"api"`
	Calls int    `json:"calls"`
}

type reach struct {
	Services int `json:"services"`
	APIs     int `json:"apis"`
}

type entrypoint struct {
	Service  string    `json:"service"`
	RootAPIs []rootAPI `json:"root_apis"`
	// What prune keeps with this service as its entry.
	Reach reach `json:"reach"`
	// The services reached, as a tree: each one expanded where it first
	// appears, and named with a trailing " …" wherever it appears again.
	Tree any `json:"tree"`
}

// Find the entry points of the system: services with an API that no other API calls
func makeEntrypointsSpec(spec wiring.WiringSpec) ([]string, error) {
	// Exists only to satisfy the SpecOption signature.
	var services []string

	if *ep_topo_in_ptr == "" {
		return services, errors.New("Input topology file not specified, set -ep_topo_in")
	}
	if *ep_out_ptr == "" {
		return services, errors.New("Output file not specified, set -ep_out")
	}

	log.Println("Parsing topology from", *ep_topo_in_ptr)
	topo, err := topology.ParseTopology(*ep_topo_in_ptr)
	if err != nil {
		return services, err
	}

	called := make(map[string]bool)
	for _, service := range topo.Services {
		for _, api := range service.APIs {
			for _, outcall := range api.Outcalls {
				called[apiKey(outcall.ServiceName, outcall.APIName)] = true
			}
		}
	}

	var entrypoints []entrypoint
	for _, service := range topo.Services {
		var roots []rootAPI
		for _, api := range service.APIs {
			if !called[apiKey(service.Name, api.ID)] {
				roots = append(roots, rootAPI{API: api.ID, Calls: api.Calls})
			}
		}
		if len(roots) == 0 {
			continue
		}
		reachable, err := reachableAPIs(topo, service.Name)
		if err != nil {
			return services, err
		}
		ep := entrypoint{Service: service.Name, RootAPIs: roots, Tree: serviceTree(topo, reachable, service.Name)}
		ep.Reach.APIs = len(reachable)
		ep.Reach.Services = countServices(reachable)
		entrypoints = append(entrypoints, ep)
	}
	if len(entrypoints) == 0 {
		return services, errors.New("no entry points: every API in the topology is called by another")
	}

	slices.SortFunc(entrypoints, func(a, b entrypoint) int {
		if c := rootCalls(b) - rootCalls(a); c != 0 {
			return c
		}
		return strings.Compare(a.Service, b.Service)
	})
	for _, ep := range entrypoints {
		log.Printf("Entry point %s: %d root APIs (%d calls), reaches %d services, %d APIs",
			ep.Service, len(ep.RootAPIs), rootCalls(ep), ep.Reach.Services, ep.Reach.APIs)
	}

	data, err := json.MarshalIndent(map[string][]entrypoint{"entrypoints": entrypoints}, "", "  ")
	if err != nil {
		return services, err
	}
	err = os.WriteFile(*ep_out_ptr, data, 0644)
	if err != nil {
		return services, err
	}
	log.Println("Wrote entry points to", *ep_out_ptr)

	return services, nil
}

func rootCalls(ep entrypoint) int {
	calls := 0
	for _, r := range ep.RootAPIs {
		calls += r.Calls
	}
	return calls
}

func countServices(reachable map[string]bool) int {
	seen := make(map[string]bool)
	for key := range reachable {
		service, _, _ := strings.Cut(key, "\x00")
		seen[service] = true
	}
	return len(seen)
}

// serviceTree is the services the reachable APIs call, from entry down: a
// service is a name when it calls no other service, else {name: [children]}.
func serviceTree(topo *topology.Topology, reachable map[string]bool, entry string) any {
	callees := make(map[string]map[string]bool)
	for _, service := range topo.Services {
		for _, api := range service.APIs {
			if !reachable[apiKey(service.Name, api.ID)] {
				continue
			}
			for _, outcall := range api.Outcalls {
				if outcall.ServiceName == service.Name {
					continue
				}
				if callees[service.Name] == nil {
					callees[service.Name] = make(map[string]bool)
				}
				callees[service.Name][outcall.ServiceName] = true
			}
		}
	}

	expanded := make(map[string]bool)
	var tree func(service string) any
	tree = func(service string) any {
		if expanded[service] {
			return service + " …"
		}
		expanded[service] = true
		names := make([]string, 0, len(callees[service]))
		for name := range callees[service] {
			names = append(names, name)
		}
		if len(names) == 0 {
			return service
		}
		slices.Sort(names)
		children := make([]any, 0, len(names))
		for _, name := range names {
			children = append(children, tree(name))
		}
		return map[string][]any{service: children}
	}
	return tree(entry)
}
