package specs

import (
	"errors"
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

var work_ptr = flag.String("work", "sleep", "How a service spends the time its model gives it. sleep waits. mmul keeps a CPU busy, for experiments that need real CPU load")
var entry_service_ptr = flag.String("entry_service", "", "Service the generated workload sends requests to, named as in your traces")

var Composite = cmdbuilder.SpecOption{
	Name:        "composite",
	Description: "Generates the composite, one service for each service in the topology from -topo_file, each timed by the model from -model_file",
	Build:       makeCompositeSpec,
}

func makeCompositeSpec(spec wiring.WiringSpec) ([]string, error) {
	var services []string

	if *entry_service_ptr == "" {
		return services, errors.New("Entry service not specified, set -entry_service")
	}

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
		return services, fmt.Errorf("entry service %q is not in your traces, set -entry_service to a service named in them", *entry_service_ptr)
	}

	log.Println("Reading the model from", *model_file_ptr)
	gcmStateInfo, err := topology.ParseGCMStateInfo(*model_file_ptr)
	if err != nil {
		return services, err
	}

	log.Println("Creating composite workflow")

	noise, chainTransitions, chainExecs := "empirical", true, true
	tracePreservation, traceLocalCalls := false, false
	callLatency, correction, recordWork := "reported", "live", false
	all_services, err := palette.CreateStateCompositeWorkflow(spec, topo, gcmStateInfo, "./workflow", "workflow", "workflow",
		*entry_service_ptr, *work_ptr, noise, chainTransitions, chainExecs, tracePreservation, traceLocalCalls, callLatency, correction, recordWork)
	if err != nil {
		return services, err
	}
	log.Println("Workflow has", len(all_services), "services")

	jaeger_collector := jaeger.Collector(spec, "jaeger")

	applyDefaults := func(serviceName string) string {
		if serviceName == palette.ServiceName(*entry_service_ptr) {
			opentelemetry.InstrumentWithoutClientSpans(spec, serviceName, jaeger_collector)
		} else {
			opentelemetry.Instrument(spec, serviceName, jaeger_collector)
		}
		http.Deploy(spec, serviceName)
		goproc.Deploy(spec, serviceName)
		return linuxcontainer.Deploy(spec, serviceName)
	}

	for _, s := range all_services {
		if s == "wlgen" {
			services = append(services, s)
			continue
		}
		services = append(services, applyDefaults(s))
	}

	return services, nil
}
