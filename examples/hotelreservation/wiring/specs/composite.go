package specs

import (
	"errors"
	"flag"
	"github.com/blueprint-uservices/blueprint/plugins/grpc"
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

var workload_mechanism_pfa_gcm = flag.String("work_mech_composite", "mmul", "Mechanism to use for workload in PFA+GCM mode (mmul/sleep/sleep-ticker)")
var noise_mechanism_pfa_gcm = flag.String("noise_mech_composite", "gaussian", "Mechanism to use for causal sampler noise in PFA+GCM mode (gaussian/none)")
var composite_models_ptr = flag.String("composite_models", "api", "Causal models to generate from: api (causal_info_file) or state (state_info_file)")
var chain_transitions_ptr = flag.Bool("chain_transitions", true, "Route states on the call chain where the fit has a model for it; false keeps the fixed PFA probabilities")
var chain_execs_ptr = flag.Bool("chain_execs", true, "Sample local exec from the caller's and grandparent's terms where the fit has them; false keeps the pooled distribution")
var trace_intervention_ptr = flag.Bool("trace_intervention", false, "Calls downscaling made local record their original client and server spans and spend the network overhead")
var trace_local_calls_ptr = flag.Bool("trace_local_calls", false, "Calls local in the original system record their server span")
var correction_ptr = flag.String("correction", "live", "live: each API spends its model's latency - the time elapsed before its work, and reports it to its caller; static: it does its own part of its model latency (its children's reported model latencies as inputs) plus its recalibration param, read at startup from /palette_calibration.json (calibrate_loop.py), nothing measured at runtime")
var record_work_ptr = flag.Bool("record_work", false, "Each API call adds a palette.work span event with its target, exec and work, each modelled call gap a palette.call event")
var call_latency_ptr = flag.String("call_latency", "overhead", "a call's cost input: reported (the callee's model latency), wall (its measured wall time) or overhead (reported + a draw of the learned overhead); wall is live correction only, and static correction always adds the overhead")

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
		addLatency(spec, serviceName)
		if serviceName == entryService {
			// entryService's only caller is wlgen; a plain Instrument() would
			// also wrap wlgen's outgoing call as a client span, which is what
			// makes wlgen show up as a phantom service in the collected
			// traces. InstrumentWithoutClientSpans keeps entryService's own
			// server-side span and drops only that one.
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

	log.Println("Creating composite workflow from", *composite_models_ptr, "level models")
	var all_services []string
	switch *composite_models_ptr {
	case "api":
		gcmInfo, err := topology.ParseGCMInfo(*causal_info_file_ptr)
		if err != nil {
			return services, err
		}
		all_services, err = palette.CreateCompositeWorkflow(spec, topo, gcmInfo, "./workflow", "workflow", "workflow", entryService, *workload_mechanism_pfa_gcm, *noise_mechanism_pfa_gcm)
	case "state":
		stateInfo, perr := topology.ParseGCMStateInfo(*state_info_file_ptr)
		if perr != nil {
			return services, perr
		}
		all_services, err = palette.CreateStateCompositeWorkflow(spec, topo, stateInfo, "./workflow", "workflow", "workflow", entryService, *workload_mechanism_pfa_gcm, *noise_mechanism_pfa_gcm, *chain_transitions_ptr, *chain_execs_ptr, *trace_intervention_ptr, *trace_local_calls_ptr, *correction_ptr, *record_work_ptr, *call_latency_ptr)
	default:
		return services, errors.New("unknown -composite_models " + *composite_models_ptr + ", valid options are: api, state")
	}
	if err != nil {
		return services, err
	}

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
