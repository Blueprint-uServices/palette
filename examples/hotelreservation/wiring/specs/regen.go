package specs

import (
	"errors"
	"flag"
	"fmt"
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

var workload_mechanism_regen = flag.String("work_mech_reg", "mmul", "Mechanism to use for workload (mmul/sleep/sleep-ticker)")

var gen_type = flag.String("gen_type", "concurrent", "Strategy for generating outcalls (concurrent/sequential/pfa)")

// Regen deploys the topology without the causal model, issuing every outgoing
// call according to one fixed strategy rather than the execution pattern the
// traces recorded. It is the baseline the composite spec is measured against:
// "all sequential" and "all concurrent" are what a generator without a PFA
// reduces to, so the difference between them and composite isolates what
// modelling execution order actually buys.
//
// Deployment matches composite exactly - same instrumentation, same transports,
// same process and container layout - so the only variable between the two is
// how outcalls are ordered.
var Regen = cmdbuilder.SpecOption{
	Name:        "regen",
	Description: "Deploys each service from a topology file using one fixed outcall strategy (no causal model); the baseline for composite",
	Build:       makeRegenSpec,
}

func makeRegenSpec(spec wiring.WiringSpec) ([]string, error) {
	if *gen_type != "concurrent" && *gen_type != "sequential" && *gen_type != "pfa" {
		return []string{}, errors.New(fmt.Sprintf("Invalid selection for outcall generation type %s", *gen_type))
	}
	if err := palette.SetExecutionMode(*gen_type); err != nil {
		return []string{}, err
	}

	jaeger_collector := jaeger.Collector(spec, "jaeger")
	// Must match the workload_service passed to CreateWorkflow below.
	const entryService = "frontend_service"
	var services []string
	apply_defaults := func(spec wiring.WiringSpec, serviceName string) string {
		services = append(services, serviceName)
		// Identical to composite's apply_defaults. Keep the two in step: any
		// divergence here shows up in the comparison as if it were an effect of
		// the execution model.
		if serviceName == entryService {
			opentelemetry.InstrumentWithoutClientSpans(spec, serviceName, jaeger_collector)
			http.Deploy(spec, serviceName)
		} else {
			opentelemetry.Instrument(spec, serviceName, jaeger_collector)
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

	log.Println("Creating workflow in", *gen_type, "mode")
	all_services, err := palette.CreateWorkflow(spec, topo, "./workflow", "workflow", "workflow", entryService, *workload_mechanism_regen)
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
