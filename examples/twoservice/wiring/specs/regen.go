package specs

import (
	"errors"
	"flag"
	"fmt"
	"log"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
	"github.com/blueprint-uservices/blueprint/plugins/http"
	"github.com/blueprint-uservices/blueprint/plugins/jaeger"
	"github.com/blueprint-uservices/blueprint/plugins/linuxcontainer"
	"github.com/blueprint-uservices/blueprint/plugins/opentelemetry"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var workload_mechanism_regen = flag.String("work_mech_reg", "mmul", "Mechanism to use for workload (mmul/sleep/sleep-ticker)")

var Regen = cmdbuilder.SpecOption{
	Name:        "regen",
	Description: "Deploys each service from a topology file in a separate container with http and applies distributed tracing",
	Build:       makeRegenSpec,
}

var gen_type = flag.String("gen_type", "concurrent", "Name of the strategy used for generating outcalls (One of: concurrent, sequential, pfa)")

func makeRegenSpec(spec wiring.WiringSpec) ([]string, error) {
	if *gen_type != "concurrent" && *gen_type != "sequential" && *gen_type != "pfa" {
		return []string{}, errors.New(fmt.Sprintf("Invalid selection for outcall generation type %s", *gen_type))
	}
	palette.SetExecutionMode(*gen_type)
	jaeger_collector := jaeger.Collector(spec, "jaeger")
	var services []string
	apply_defaults := func(spec wiring.WiringSpec, serviceName string) string {
		services = append(services, serviceName)
		opentelemetry.InstrumentWithoutClientSpans(spec, serviceName, jaeger_collector)
		http.Deploy(spec, serviceName)
		goproc.Deploy(spec, serviceName)
		return linuxcontainer.Deploy(spec, serviceName)
	}

	log.Println("Parsing topology")
	topo, err := topology.ParseTopology(*topo_file_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Topology has ", len(topo.Services), "services")

	log.Println("Creating workflow")
	all_services, err := palette.CreateWorkflow(spec, topo, "./workflow", "workflow", "workflow", "servicea", *workload_mechanism_regen)
	if err != nil {
		return services, err
	}
	log.Println("Topology has ", len(all_services), "services")

	for _, s := range all_services {
		if s == "wlgen" {
			services = append(services, s)
			continue
		}
		updated_name := apply_defaults(spec, s)
		services = append(services, updated_name)
	}

	return services, nil
}
