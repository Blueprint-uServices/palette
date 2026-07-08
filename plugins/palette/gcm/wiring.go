package gcm

import (
	"log/slog"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/blueprint"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/coreplugins/pointer"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/ir"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/golang"
)

// Instrument wraps a service with GCM baggage propagation wrappers.
// It adds client-side wrappers that propagate baggage downstream and server-side wrappers
// that receive and inject baggage into the context, enabling causal latency prediction.
// The service must already be a pointer-based service for wrappers to be applied.
func Instrument(spec wiring.WiringSpec, serviceName string) {
	clientWrapper := serviceName + ".client.palette.gcm"
	serverWrapper := serviceName + ".server.palette.gcm"

	ptr := pointer.GetPointer(spec, serviceName)
	if ptr == nil {
		slog.Error("Unable to instrument " + serviceName + " using Palette GCM Baggage propagation as it is not a pointer")
	}

	clientNext := ptr.AddSrcModifier(spec, clientWrapper)
	spec.Define(clientWrapper, &GCMClientWrapper{}, func(ns wiring.Namespace) (ir.IRNode, error) {
		var wrapped golang.Service
		if err := ns.Get(clientNext, &wrapped); err != nil {
			return nil, blueprint.Errorf("GCMBaggageClient %s expected %s to be a golang.Service, but encountered %s", clientWrapper, clientNext, err)
		}

		return newGCMClientWrapper(clientWrapper, wrapped)
	})

	serverNext := ptr.AddDstModifier(spec, serverWrapper)
	spec.Define(serverWrapper, &GCMServerWrapper{}, func(ns wiring.Namespace) (ir.IRNode, error) {
		var wrapped golang.Service
		if err := ns.Get(serverNext, &wrapped); err != nil {
			return nil, blueprint.Errorf("GCMBaggageServer %s expected %s to be a golang service but encountered %s", serverWrapper, serverNext, wrapped)
		}
		return newGCMServerWrapper(serverWrapper, wrapped)
	})
}
