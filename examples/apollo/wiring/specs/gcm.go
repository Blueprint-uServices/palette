package specs

import (
	"flag"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
	"github.com/blueprint-uservices/blueprint/plugins/http"
	"github.com/blueprint-uservices/blueprint/plugins/jaeger"
	"github.com/blueprint-uservices/blueprint/plugins/linuxcontainer"
	"github.com/blueprint-uservices/blueprint/plugins/opentelemetry"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"log"
)

var workload_mechanism = flag.String("work_mech", "mmul", "Mechanism to use for workload (mmul/sleep)")
var noise_mechanism = flag.String("noise_mech", "empirical", "Mechanism to use for causal sampler noise (gaussian/empirical/none)")

var GCM = cmdbuilder.SpecOption{
	Name:        "gcm",
	Description: "Deploys each service from a topology file in a separate container with http, applies distributed tracing, samples work from the causal model",
	Build:       makeGCMSpec,
}

func makeGCMSpec(spec wiring.WiringSpec) ([]string, error) {
	jaeger_collector := jaeger.Collector(spec, "jaeger")
	var services []string
	apply_defaults := func(spec wiring.WiringSpec, serviceName string) string {
		services = append(services, serviceName)
		if serviceName == "servicea" {
			opentelemetry.InstrumentWithoutClientSpans(spec, serviceName, jaeger_collector)
		} else {
			opentelemetry.Instrument(spec, serviceName, jaeger_collector)
		}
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

	gcmInfo, err := topology.ParseGCMInfo(*causal_info_file_ptr)
	if err != nil {
		return services, err
	}

	log.Println("Creating workflow")
	all_services, err := palette.CreateGCMWorkflow(spec, topo, gcmInfo, "./workflow", "workflow", "workflow", "servicea", *workload_mechanism, *noise_mechanism)
	if err != nil {
		return services, err
	}
	log.Println("Workflow has ", len(all_services), "services")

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
