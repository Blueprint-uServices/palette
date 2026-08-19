package specs

import (
	"flag"
	"log"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
	"github.com/blueprint-uservices/blueprint/plugins/grpc"
	"github.com/blueprint-uservices/blueprint/plugins/http"
	"github.com/blueprint-uservices/blueprint/plugins/jaeger"
	"github.com/blueprint-uservices/blueprint/plugins/linuxcontainer"
	"github.com/blueprint-uservices/blueprint/plugins/opentelemetry"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var workload_mechanism_pfa_gcm = flag.String("work_mech_composite", "mmul", "Mechanism to use for workload in PFA+GCM mode (mmul/sleep)")
var noise_mechanism_pfa_gcm = flag.String("noise_mech_composite", "gaussian", "Mechanism to use for causal sampler noise in PFA+GCM mode (gaussian/none)")

var Composite = cmdbuilder.SpecOption{
	Name:        "composite",
	Description: "Deploys each service using PFA state machines with GCM-based runtime and causal work correction",
	Build:       makeCompositeSpec,
}

func makeCompositeSpec(spec wiring.WiringSpec) ([]string, error) {
	jaeger_collector := jaeger.Collector(spec, "jaeger")
	// Also the workload_service argument passed to CreateCompositeWorkflow
	// below - both must refer to the same service.
	const entryService = "frontend_service"
	var services []string
	apply_defaults := func(spec wiring.WiringSpec, serviceName string) string {
		services = append(services, serviceName)
		if serviceName == entryService {
			// entryService's only caller is wlgen; a plain Instrument() would
			// also wrap wlgen's outgoing call as a client span, which is what
			// makes wlgen show up as a phantom service in the collected
			// traces. InstrumentWithoutClientSpans keeps entryService's own
			// server-side span and drops only that one.
			opentelemetry.InstrumentWithoutClientSpans(spec, serviceName, jaeger_collector)
			// The workload generator drives the entry service over HTTP, which is
			// how original.go exposes it too
			http.Deploy(spec, serviceName)
		} else {
			opentelemetry.Instrument(spec, serviceName, jaeger_collector)
			// original.go deploys every internal service over gRPC. Matching it
			// keeps the transport itself out of the comparison
			grpc.Deploy(spec, serviceName)
		}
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

	log.Println("Creating composite workflow")
	all_services, err := palette.CreateCompositeWorkflow(spec, topo, gcmInfo, "./workflow", "workflow", "workflow", entryService, *workload_mechanism_pfa_gcm, *noise_mechanism_pfa_gcm)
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
