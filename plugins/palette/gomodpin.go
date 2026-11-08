package palette

import (
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/ir"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/golang"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
)

// GRPCPin is the newest gRPC that builds with go 1.25, which Blueprint
// hard-codes for every process (golang:1.25 images, go 1.25 in go.work).
// Without a requirement, go mod tidy resolves generated gRPC code's import to
// the newest gRPC, and from v1.85.0 that needs go 1.26. Tidy keeps a
// requirement already present, and drops it from processes that don't use gRPC.
const GRPCPin = "v1.84.0"

// goModPin does nothing at runtime: it only requires a module at a fixed
// version in the go.mod of the process it is added to.
type goModPin struct {
	name, module, version string
}

func (n *goModPin) Name() string          { return n.name }
func (n *goModPin) String() string        { return n.name + " = require " + n.module + " " + n.version }
func (n *goModPin) ImplementsGolangNode() {}
func (n *goModPin) AddInterfaces(builder golang.ModuleBuilder) error {
	return builder.Require(n.module, n.version)
}

// AddInstantiation declares an empty instance: a process builds every child it
// holds at startup and treats one it can't build as an error.
func (n *goModPin) AddInstantiation(builder golang.NamespaceBuilder) error {
	if builder.Visited(n.name) {
		return nil
	}
	return builder.Declare(n.name, `func(n *golang.Namespace) (any, error) { return struct{}{}, nil }`)
}

// PinGRPC pins gRPC to GRPCPin in the process procName, for processes built
// from hand-written workflows. Generated palette services pin it themselves.
func PinGRPC(spec wiring.WiringSpec, procName string) {
	name := procName + ".grpc_pin"
	spec.Define(name, &goModPin{}, func(ns wiring.Namespace) (ir.IRNode, error) {
		return &goModPin{name: name, module: "google.golang.org/grpc", version: GRPCPin}, nil
	})
	goproc.AddToProcess(spec, procName, name)
}
