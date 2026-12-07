package specs

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/aletheia"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/storage"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var entry_service_ptr = flag.String("entry_service", "", "Any service in the topology: the generator always emits a workload client for one, though nothing here runs it")
var workload_mechanism_default = flag.String("work_mech_default", "sleep", "Mechanism to use for workload (mmul/sleep)")

var storageChoices = flag.String("storage_choices", "", "JSON file selecting Blueprint backend realizations by storage site or store, and Aletheia violations")

// storageSetup is what the storage choices resolve to.
type storageSetup struct {
	options storage.Options
	plan    storage.Plan
	rules   []aletheia.Rule
}

// configureStorage also returns the resolved storage setup, nil without -storage_choices.
func configureStorage(spec wiring.WiringSpec, topo *topology.Topology) (wiring.WiringSpec, *storageSetup, error) {
	if *storageChoices == "" {
		return spec, nil, nil
	}
	file, err := os.Open(*storageChoices)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	var config struct {
		storage.Options
		Violations []aletheia.Rule `json:"violations"`
	}
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return nil, nil, fmt.Errorf("parse storage choices: %w", err)
	}
	options, err := aletheia.WithViolations(config.Options, config.Violations)
	if err != nil {
		return nil, nil, err
	}
	plan, err := storage.Resolve(topo, options)
	if err != nil {
		return nil, nil, err
	}
	setup := &storageSetup{options: options, plan: plan, rules: config.Violations}
	return palette.WithStorageRealizations(spec, options), setup, nil
}

var Default = cmdbuilder.SpecOption{
	Name:        "default",
	Description: "Generates the workflow of the whole topology file named by -topo_file, with each API making its calls one after another and storage sites realized as -storage_choices selects, and the wiring spec Aletheia analyses it with; deploys nothing",
	Build:       makeDefaultSpec,
}

func makeDefaultSpec(spec wiring.WiringSpec) ([]string, error) {
	var services []string

	if *entry_service_ptr == "" {
		return services, errors.New("Entry service not specified, set -entry_service")
	}

	log.Println("Parsing topology from", *topo_file_ptr)
	topo, err := topology.ParseTopology(*topo_file_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Topology has", len(topo.Services), "services")

	found := false
	for _, service := range topo.Services {
		if strings.EqualFold(service.Name, *entry_service_ptr) {
			found = true
			break
		}
	}
	if !found {
		return services, fmt.Errorf("workload service %q is not in %s; set -entry_service to a service this topology has",
			*entry_service_ptr, *topo_file_ptr)
	}

	// Sequential calls leave no channels in the generated methods, which
	// Aletheia's analysis rejects (examples/aletheia-ri2/README.md).
	if err := palette.SetExecutionMode("sequential"); err != nil {
		return services, err
	}

	spec, setup, err := configureStorage(spec, topo)
	if err != nil {
		return services, err
	}
	log.Println("Creating workflow")
	all_services, err := palette.CreateWorkflow(spec, topo, "./workflow", "workflow", "workflow", *entry_service_ptr, *workload_mechanism_default)
	if err != nil {
		return services, err
	}
	log.Println("Workflow has", len(all_services), "services")

	// The workload client is not part of the analysed system.
	services = slices.DeleteFunc(all_services, func(s string) bool { return s == "wlgen" })
	nodes, routes := map[string]string{}, map[string]string{}
	if setup != nil {
		for name, adapter := range setup.plan.Adapters {
			nodes[name] = adapter.Node
		}
		routes = setup.plan.Routes
	}
	roots, stubs := rootsAndStubs(topo, routes)
	services = slices.DeleteFunc(services, func(s string) bool { return stubs[s] })
	log.Println("Writing analysis spec to", *analysis_spec_ptr, "without", len(stubs), "services that only hold storage sites")
	entries, err := writeAnalysisSpec(spec, "./workflow", services, nodes, roots)
	if err != nil {
		return nil, err
	}
	log.Println("Writing faults to", *faults_file_ptr)
	if err := writeFaults(topo, setup, entries, "./workflow"); err != nil {
		return nil, err
	}

	// Only the workflow is needed: nothing is deployed.
	return []string{defineNoArtifacts(spec)}, nil
}
