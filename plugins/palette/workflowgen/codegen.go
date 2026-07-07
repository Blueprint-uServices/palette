package workflowgen

import (
	"strings"

	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
	"github.com/blueprint-uservices/palette/plugins/palette/benchmark"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

// Generator generates Go service implementations from specifications.
// It uses Go templates to create service code with different execution modes.
type Generator struct {
	// Output directory for generated code files
	Outdir string
	// Go package name for generated code
	PackageName string
}

func NewGenerator(outdir string, packageName string) *Generator {
	return &Generator{Outdir: outdir, PackageName: packageName}
}

// Outcall represents a service-to-service call within an API implementation.
type Outcall struct {
	// Likelihood (0-100) that this outcall occurs
	Probability int
	// Name of the target service
	ServiceName string
	// Name of the API method being called
	APIName string
	// Size of the message in bytes sent to the remote service
	MsgSize int64
}

// APIInfo contains all information needed to generate a service API method.
// It includes execution configurations, outcalls, and optional PFA state definitions.
type APIInfo struct {
	// API method name
	Name string
	// Request message size in bytes
	MsgSize int64
	// Response message size in bytes
	ResultSize int64
	// Benchmark configurations matching execution times
	Configs []benchmark.Config
	// All possible outcalls from this API
	Outcalls []Outcall
	// PFA state definitions (used in PFA execution mode)
	States []topology.State
	// Lookup table for outcalls by ID
	OutcallMap map[string]Outcall
}

// ServiceSpec contains the complete specification for a service implementation.
// It defines the service's APIs, dependencies, and execution characteristics.
type ServiceSpec struct {
	// Service identifier
	Name string
	// Indicates if any APIs in this service make outcalls to other services
	HasOutcalls bool
	// Indicates if any PFA states execute outcalls concurrently
	HasConcurrentStates bool
	// Indicates if any PFA states have state transitions
	HasTransitions bool
	// Maps service names to their dependency status
	Dependencies map[string]bool
	// Maps API names to their APIInfo configurations
	APIConfigs map[string]APIInfo
}

// NeedsRand returns true if this service needs the math/rand package.
// Random generation is needed if the service has probabilistic outcalls or state transitions.
func (s *ServiceSpec) NeedsRand() bool {
	return s.HasOutcalls || s.HasTransitions
}

// Generate generates a service implementation using concurrent outcall pattern.
// Multiple outcalls from an API are executed in parallel with WaitGroup synchronization.
func (g *Generator) Generate(s *ServiceSpec, workload_mechanism string) error {
	args := serviceArgs{}
	args.Spec = *s
	args.Name = strings.Title(s.Name)
	args.IfaceName = ServiceIfaceName(s.Name)
	args.Package = g.PackageName
	args.ConstructorString = s.ConsString()
	args.WorkloadMechanism = workload_mechanism
	filename := g.Outdir + "/" + strings.Title(s.Name) + ".go"
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGen", concurrentOutcallServiceTemplate, args, filename)
}

// GenerateSequential generates a service implementation using sequential outcall pattern.
// Outcalls from an API are executed one after another in order.
func (g *Generator) GenerateSequential(s *ServiceSpec, workload_mechanism string) error {
	args := serviceArgs{}
	args.Spec = *s
	args.Name = strings.Title(s.Name)
	args.IfaceName = ServiceIfaceName(s.Name)
	args.Package = g.PackageName
	args.ConstructorString = s.ConsString()
	filename := g.Outdir + "/" + strings.Title(s.Name) + ".go"
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGen", sequentialOucallServiceTemplate, args, filename)
}

// GeneratePFA generates a service implementation using Probabilistic Finite Automata patterns.
// APIs are structured as state machines where each state can have probabilistic transitions and outcalls.
// This allows for complex request flow patterns extracted from traced execution.
func (g *Generator) GeneratePFA(s *ServiceSpec, workload_mechanism string) error {
	sargs := serviceArgs{}
	sargs.Spec = *s
	sargs.Name = strings.Title(s.Name)
	sargs.IfaceName = ServiceIfaceName(s.Name)
	sargs.Package = g.PackageName
	sargs.ConstructorString = s.ConsString()
	sargs.WorkloadMechanism = workload_mechanism
	filename := g.Outdir + "/" + strings.Title(s.Name) + ".go"
	args := fsmArgs{sargs}
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGenPFA", pfaOutcallServiceTemplate, &args, filename)
}

// GenerateModFile generates the go.mod file for the generated services.
// This file specifies the module name and required dependencies.
func (g *Generator) GenerateModFile(module_name string) error {
	args := serviceArgs{}
	args.Name = module_name
	filename := g.Outdir + "/go.mod"
	return gogen.ExecuteTemplateToFile("PaletteWorkflowModGen", modTemplate, args, filename)
}

// ConsString generates the Go constructor parameter list for a service.
// It includes a context parameter followed by all dependencies in sorted order.
func (s *ServiceSpec) ConsString() string {
	var res string
	var args []string
	args = append(args, "ctx context.Context")
	ordered_deps := OrderDependencies(s.Dependencies)
	for _, d := range ordered_deps {
		args = append(args, d+" "+ServiceIfaceName(d))
	}
	res = strings.Join(args, ",")
	return res
}

// serviceArgs are template arguments passed to code generation templates for services.
// They contain all necessary information for generating service interface and implementation.
type serviceArgs struct {
	// Service name (title-cased)
	Name string
	// Go interface name for the service
	IfaceName string
	// Go package name for generated code
	Package string
	// Parameter list for the constructor function
	ConstructorString string
	// Service specification with API and execution details
	Spec ServiceSpec
	// Either "mmul" or "sleep" for work simulation
	WorkloadMechanism string
}

// modTemplate is a Go template for generating go.mod files with proper dependencies.
var modTemplate = `module {{.Name}}

go 1.21

require github.com/blueprint-uservices/palette/runtime v0.0.0

replace github.com/blueprint-uservices/palette/runtime => ../../../../runtime`
