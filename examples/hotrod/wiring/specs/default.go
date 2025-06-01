package specs

import (
	"errors"
	"flag"
	"log"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
	"github.com/blueprint-uservices/blueprint/plugins/http"
	"github.com/blueprint-uservices/blueprint/plugins/linuxcontainer"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/opentelemetry"
)

var Default = cmdbuilder.SpecOption{
	Name:        "default",
	Description: "Parses a json trace file to extract the services and their dependencies and then deploys each service in a separate container with HTTP",
	Build:       makeDefaultSpec,
}

var trace_dir = flag.String("trace_dir", "", "Path to directory containing json trace files (required argument)")

func makeDefaultSpec(spec wiring.WiringSpec) ([]string, error) {
	var services []string

	if *trace_dir == "" {
		return []string{}, errors.New("Trace directory not specified")
	}

	tg := opentelemetry.NewTopologyGenerator()

	err := tg.ParseTraces(*trace_dir)
	if err != nil {
		return []string{}, err
	}

	log.Println("Generating topology")
	topo, err := tg.GenerateTopology()

	if err != nil {
		return services, err
	}

	log.Println("Writing topology to file")
	topo_file := "./hotrod_topology.json"

	err = topo.WriteToFile(topo_file)
	if err != nil {
		return services, err
	}

	log.Println("Topology has ", len(topo.Services), " services")

	log.Println("Creating the workflow")
	all_services, err := palette.CreateWorkflow(spec, topo, "./workflow", "workflow", "github.com/blueprint-uservices/palette/examples/hotrod/workflow", "driver")
	if err != nil {
		return services, err
	}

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
