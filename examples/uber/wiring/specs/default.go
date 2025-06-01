package specs

import (
	"log"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
	"github.com/blueprint-uservices/blueprint/plugins/http"
	"github.com/blueprint-uservices/blueprint/plugins/linuxcontainer"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var Default = cmdbuilder.SpecOption{
	Name:        "default",
	Description: "Generates a system from the topology file",
	Build:       makeDefaultSpec,
}

func makeDefaultSpec(spec wiring.WiringSpec) ([]string, error) {
	var services []string

	log.Println("Parsing topology")
	topo, err := topology.ParseTopology(*topo_file_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Topology has ", len(topo.Services), "services")

	log.Println("Creating workflow")
	all_services, err := palette.CreateWorkflow(spec, topo, "./workflow", "workflow", "github.com/blueprint-uservices/palette/examples/uber/workflow", "Service618")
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
