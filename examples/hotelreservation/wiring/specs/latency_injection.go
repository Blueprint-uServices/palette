package specs

import (
	"flag"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/latency"
)

var latency_service_ptr = flag.String("latency_service", "", "Service that sleeps -latency before handling each request")
var latency_ptr = flag.String("latency", "0ms", "Latency added to -latency_service, e.g. 2ms")

// injectLatency must come before the service's other modifiers, so its server span covers the sleep.
func injectLatency(spec wiring.WiringSpec, serviceName string) {
	if serviceName == *latency_service_ptr {
		latency.AddFixed(spec, serviceName, *latency_ptr)
	}
}
