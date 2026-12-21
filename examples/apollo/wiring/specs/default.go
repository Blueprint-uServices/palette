package specs

import (
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
	"github.com/blueprint-uservices/blueprint/plugins/http"
	"github.com/blueprint-uservices/blueprint/plugins/jaeger"
	"github.com/blueprint-uservices/blueprint/plugins/linuxcontainer"
	"github.com/blueprint-uservices/blueprint/plugins/opentelemetry"
	wf "github.com/blueprint-uservices/blueprint/plugins/workflow"
	"github.com/blueprint-uservices/blueprint/plugins/workload"
	"github.com/blueprint-uservices/palette/apollo/workflow"
	"github.com/blueprint-uservices/palette/apollo/workloadgen"
)

var Default = cmdbuilder.SpecOption{
	Name:        "default",
	Description: "Deploys each service in a separate container with http, uses mongodb as NoSQL database backends, and applies distributed tracing",
	Build:       makeTracingSpec,
}

func makeTracingSpec(spec wiring.WiringSpec) ([]string, error) {
	jaeger_collector := jaeger.Collector(spec, "jaeger")
	var services []string
	apply_defaults := func(spec wiring.WiringSpec, serviceName string) string {
		services = append(services, serviceName)
		injectLatency(spec, serviceName)
		if serviceName == "servicea" {
			opentelemetry.InstrumentWithoutClientSpans(spec, serviceName, jaeger_collector)
		} else {
			opentelemetry.Instrument(spec, serviceName, jaeger_collector)
		}
		http.Deploy(spec, serviceName)
		goproc.Deploy(spec, serviceName)
		return linuxcontainer.Deploy(spec, serviceName)
	}

	serviceE := wf.Service[workflow.ServiceE](spec, "servicee")
	serviceD := wf.Service[workflow.ServiceD](spec, "serviced", serviceE)
	serviceC := wf.Service[workflow.ServiceC](spec, "servicec", serviceD, serviceE)
	serviceB := wf.Service[workflow.ServiceB](spec, "serviceb", serviceC, serviceD, serviceE)
	serviceF := wf.Service[workflow.ServiceF](spec, "servicef", serviceB)
	serviceA := wf.Service[workflow.ServiceA](spec, "servicea", serviceB, serviceC, serviceD, serviceF)
	apply_defaults(spec, serviceA)
	apply_defaults(spec, serviceB)
	apply_defaults(spec, serviceC)
	apply_defaults(spec, serviceD)
	apply_defaults(spec, serviceE)
	apply_defaults(spec, serviceF)

	wlgen := workload.Generator[workloadgen.ComplexWorkload](spec, "wlgen", serviceA)
	services = append(services, wlgen)

	return services, nil
}
