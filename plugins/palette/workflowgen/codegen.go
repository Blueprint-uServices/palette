package workflowgen

import (
	"strings"

	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
	"github.com/blueprint-uservices/palette/plugins/palette/benchmark"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

type Generator struct {
	Outdir      string
	PackageName string
}

func NewGenerator(outdir string, packageName string) *Generator {
	return &Generator{Outdir: outdir, PackageName: packageName}
}

type Outcall struct {
	Probability    int
	ServiceName    string
	APIName        string
	MsgSize        int64
	IsLocal        bool
	InjectOverhead bool
	OriginIface    string // callee's interface before merging (-trace_intervention)
	OwnIface       string // callee's original interface (-trace_local_calls)
}

type APIInfo struct {
	Name       string
	MsgSize    int64
	ResultSize int64
	Configs    []benchmark.Config
	Outcalls   []Outcall
	States     []topology.State
	OutcallMap map[string]Outcall
}

type ServiceSpec struct {
	Name                string
	FullName            string
	HasOutcalls         bool
	HasConcurrentStates bool
	HasTransitions      bool
	Dependencies        map[string]bool
	APIConfigs          map[string]APIInfo
}

func (s *ServiceSpec) NeedsRand() bool {
	return s.HasOutcalls || s.HasTransitions
}

func (g *Generator) Generate(s *ServiceSpec, workload_mechanism string) error {
	args := serviceArgs{}
	args.Spec = *s
	args.Name = ExportedName(s.Name)
	args.FullName = s.FullName
	args.IfaceName = ServiceIfaceName(s.Name)
	args.Package = g.PackageName
	args.ConstructorString = s.ConsString()
	args.WorkloadMechanism = workload_mechanism
	filename := g.Outdir + "/" + ExportedName(s.Name) + ".go"
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGen", concurrentOutcallServiceTemplate, args, filename)
}

func (g *Generator) GenerateSequential(s *ServiceSpec, workload_mechanism string) error {
	args := serviceArgs{}
	args.Spec = *s
	args.Name = ExportedName(s.Name)
	args.FullName = s.FullName
	args.WorkloadMechanism = workload_mechanism
	args.IfaceName = ServiceIfaceName(s.Name)
	args.Package = g.PackageName
	args.ConstructorString = s.ConsString()
	filename := g.Outdir + "/" + ExportedName(s.Name) + ".go"
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGen", sequentialOucallServiceTemplate, args, filename)
}

func (g *Generator) GeneratePFA(s *ServiceSpec, workload_mechanism string) error {
	sargs := serviceArgs{}
	sargs.Spec = *s
	sargs.Name = ExportedName(s.Name)
	sargs.FullName = s.FullName
	sargs.IfaceName = ServiceIfaceName(s.Name)
	sargs.Package = g.PackageName
	sargs.ConstructorString = s.ConsString()
	sargs.WorkloadMechanism = workload_mechanism
	filename := g.Outdir + "/" + ExportedName(s.Name) + ".go"
	args := fsmArgs{sargs}
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGenPFA", pfaOutcallServiceTemplate, &args, filename)
}

func (g *Generator) GenerateModFile(module_name string) error {
	args := serviceArgs{}
	args.Name = module_name
	filename := g.Outdir + "/go.mod"
	return gogen.ExecuteTemplateToFile("PaletteWorkflowModGen", modTemplate, args, filename)
}

// DepField is one injected dependency: the struct field name and the interface
// type it holds. Templates need both, and the interface name cannot be derived
// in-template because gogen's Title helper is strings.Title, which leaves the
// underscore in place (see ExportedName).
type DepField struct {
	Name  string
	Iface string
}

// DepFields returns the service's dependencies in a stable order.
//
// A value receiver, unlike the other ServiceSpec methods: templates reach it as
// .Spec.DepFields, and Generate and GenerateSequential pass their args by value.
// text/template cannot call a pointer-receiver method on a value that is not
// addressable, so a pointer receiver fails there with "can't evaluate field
// DepFields" while the pointer-passing generators work.
func (s ServiceSpec) DepFields() []DepField {
	ordered_deps := OrderDependencies(s.Dependencies)
	fields := make([]DepField, 0, len(ordered_deps))
	for _, d := range ordered_deps {
		fields = append(fields, DepField{Name: d, Iface: ServiceIfaceName(d)})
	}
	return fields
}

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

type serviceArgs struct {
	Name              string
	FullName          string
	IfaceName         string
	Package           string
	ConstructorString string
	Spec              ServiceSpec
	WorkloadMechanism string
}

var modTemplate = `module {{.Name}}

go 1.21

require github.com/blueprint-uservices/palette/runtime v0.0.0

replace github.com/blueprint-uservices/palette/runtime => ../../../../runtime`
