package specs

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
	"github.com/blueprint-uservices/blueprint/plugins/http"
	"github.com/blueprint-uservices/blueprint/plugins/linuxcontainer"
	"github.com/blueprint-uservices/palette/plugins/aletheia"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/storage"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var entry_service_ptr = flag.String("entry_service", "Service53", "Service the generated workload drives, matching -pr_entry_service and -ds_entry_service")
var workload_mechanism_default = flag.String("work_mech_default", "sleep", "Mechanism to use for workload (mmul/sleep)")

var storageChoices = flag.String("storage_choices", "", "JSON file selecting Blueprint backend realizations by storage site or store")

func configureStorage(spec wiring.WiringSpec) (wiring.WiringSpec, error) {
	if *storageChoices == "" {
		return spec, nil
	}
	file, err := os.Open(*storageChoices)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var config struct {
		storage.Options
		Violations []aletheia.Rule `json:"violations"`
	}
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("parse storage choices: %w", err)
	}
	options, err := aletheia.WithViolations(config.Options, config.Violations)
	if err != nil {
		return nil, err
	}
	return palette.WithStorageRealizations(spec, options), nil
}

var Default = cmdbuilder.SpecOption{
	Name:        "default",
	Description: "Generates a system from the topology file named by -topo_file, which may be the full, pruned or downscaled topology",
	Build:       makeDefaultSpec,
}

func makeDefaultSpec(spec wiring.WiringSpec) ([]string, error) {
	var services []string

	log.Println("Parsing topology from", *topo_file_ptr)
	topo, err := topology.ParseTopology(*topo_file_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Topology has ", len(topo.Services), "services")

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

	spec, err = configureStorage(spec)
	if err != nil {
		return services, err
	}
	log.Println("Creating workflow")
	all_services, err := palette.CreateWorkflow(spec, topo, "./workflow", "workflow", "workflow", *entry_service_ptr, *workload_mechanism_default)
	if err != nil {
		return services, err
	}
	log.Println("Topology has ", len(all_services), "services")

	applyDefaults := func(serviceName string) string {
		http.Deploy(spec, serviceName)
		goproc.Deploy(spec, serviceName)
		return linuxcontainer.Deploy(spec, serviceName)
	}

	for _, s := range all_services {
		updated_name := applyDefaults(s)
		services = append(services, updated_name)
	}

	return services, nil
}
