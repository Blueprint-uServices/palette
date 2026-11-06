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

var Composite = cmdbuilder.SpecOption{
	Name:        "composite",
	Description: "Deploys each service as a PFA state machine with GCM-based work prediction, from the topology named by -topo_file and the model named by -causal_info_file",
	Build:       makeCompositeSpec,
}

// Both files have to come from the same run of the process spec, or from a
// prune and downscale of that run: the causal model names its nodes after the
// topology's APIs, and a model fitted against a different topology has nothing
// to attach to.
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

	log.Println("Creating composite workflow")
	// The module is named "workflow" because that is the package name the
	// generated code imports by - see ir_dynamicworkflowservice, which builds
	// every reference as gocode.UserType{Package: PkgName}. A module declaring
	// any other path leaves those imports unresolvable.

	all_services, err := palette.CreateStateCompositeWorkflow(spec, topo, gcmStateInfo, "./workflow", "workflow", "workflow",
		*entry_service_ptr, *workload_mechanism_composite, *noise_mechanism_composite)
	if err != nil {
		return services, err
	}
	log.Println("Workflow has", len(all_services), "services")

	jaeger_collector := jaeger.Collector(spec, "jaeger")

	// Everything the topology describes. The workload generator is returned
	// alongside these but is not one of them: it drives the system rather than
	// being part of it, so it is left uninstrumented. Tracing it would add a
	// service to the traces that the model never described, and its interface is
	// not the (ctx, []byte) ([]byte, error) shape every generated service has, so
	// the wrapper written for it does not compile.
	modelled := make(map[string]bool, len(topo.Services))
	for _, service := range topo.Services {
		modelled[strings.ToLower(service.Name)] = true
	}

	applyDefaults := func(serviceName string) string {
		// Blueprint folds service names to lower case, the topology does not.
		if strings.EqualFold(serviceName, *entry_service_ptr) {
			// The entry service's only caller is the workload generator. A plain
			// Instrument would also wrap that outgoing call as a client span, and
			// the generator would then show up as a service of its own in the
			// collected traces.
			opentelemetry.InstrumentWithoutClientSpans(spec, serviceName, jaeger_collector)
		} else {
			opentelemetry.Instrument(spec, serviceName, jaeger_collector)
		}
		http.Deploy(spec, serviceName)
		goproc.Deploy(spec, serviceName)
		return linuxcontainer.Deploy(spec, serviceName)
	}

	for _, s := range all_services {
		// The workload generator is returned alongside the services but is not one
		// of them: it drives the system rather than being part of it, and
		// addWorkloadToSpec has already given it a process of its own. Deploying
		// it again would put a server in front of a client nothing calls, and that
		// server does not compile - Palette registers the generator through
		// addServiceToSpec, so Blueprint believes ImplementsRunWorkload has the
		// (ctx, []byte) ([]byte, error) shape every generated API has, while the
		// workloadgen template writes ImplementsRunWorkload(ctx) error.
		if !modelled[strings.ToLower(s)] {
			services = append(services, s)
			continue
		}
		services = append(services, applyDefaults(s))
	}

	return services, nil
}
