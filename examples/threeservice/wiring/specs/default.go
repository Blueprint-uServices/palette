package specs

import (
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
	Description: "Deploys each service in a separate container with HTTP",
	Build:       makeDefaultSpec,
}

func makeDefaultSpec(spec wiring.WiringSpec) ([]string, error) {
	var services []string

	t, err := topology.ParseTopology("./topology.json")
	if err != nil {
		return services, err
	}
	all_services, err := palette.CreateWorkflow(spec, t, "./workflow", "workflow", "github.com/blueprint-uservices/palette/examples/threeservices/workflow", "Service1")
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
