package specs

import (
	"flag"
	"fmt"
	"log"
	"strings"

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

var workload_mechanism_composite = flag.String("work_mech_composite", "sleep", "Mechanism to use for workload in PFA+GCM mode (mmul/sleep)")
var noise_mechanism_composite = flag.String("noise_mech_composite", "empirical", "Mechanism to use for causal sampler noise (gaussian/empirical/none)")
var chain_transitions_ptr = flag.Bool("chain_transitions", true, "Route states on the call chain where the fit has a model for it; false keeps the fixed PFA probabilities")
var chain_execs_ptr = flag.Bool("chain_execs", true, "Sample local exec from the caller's and grandparent's terms where the fit has them; false keeps the pooled distribution")

var Composite = cmdbuilder.SpecOption{
	Name:        "composite",
	Description: "Deploys each service as a PFA state machine with GCM-based work prediction, from the topology named by -topo_file and the model named by -causal_info_file",
	Build:       makeCompositeSpec,
}

func makeCompositeSpec(spec wiring.WiringSpec) ([]string, error) {
	var services []string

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

	log.Println("Parsing causal model from", *causal_info_file_ptr)
	gcmStateInfo, err := topology.ParseGCMStateInfo(*causal_info_file_ptr)
	if err != nil {
		return services, err
	}

	spec, err = configureStorage(spec)
	if err != nil {
		return services, err
	}
	log.Println("Creating composite workflow")

	all_services, err := palette.CreateStateCompositeWorkflow(spec, topo, gcmStateInfo, "./workflow", "workflow", "workflow",
		*entry_service_ptr, *workload_mechanism_composite, *noise_mechanism_composite, *chain_transitions_ptr, *chain_execs_ptr)
	if err != nil {
		return services, err
	}
	log.Println("Workflow has", len(all_services), "services")

	jaeger_collector := jaeger.Collector(spec, "jaeger")

	modelled := make(map[string]bool, len(topo.Services))
	for _, service := range topo.Services {
		modelled[strings.ToLower(service.Name)] = true
	}

	applyDefaults := func(serviceName string) string {
		if strings.EqualFold(serviceName, *entry_service_ptr) {
			opentelemetry.InstrumentWithoutClientSpans(spec, serviceName, jaeger_collector)
		} else {
			opentelemetry.Instrument(spec, serviceName, jaeger_collector)
		}
		http.Deploy(spec, serviceName)
		goproc.Deploy(spec, serviceName)
		return linuxcontainer.Deploy(spec, serviceName)
	}

	for _, s := range all_services {
		if !modelled[strings.ToLower(s)] && !palette.IsStorageAdapter(s) {
			services = append(services, s)
			continue
		}

		//apply defaults only to modelled services - avoids instrumenting and deploying the workload generator
		services = append(services, applyDefaults(s))
	}

	return services, nil
}
