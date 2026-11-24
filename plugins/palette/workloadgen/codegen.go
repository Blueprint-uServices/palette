package workloadgen

import (
	"fmt"
	"log"
	"os/exec"
	"strings"

	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
	"github.com/blueprint-uservices/palette/plugins/palette/workflowgen"
)

type FrontendServiceSpec struct {
	GenMethodImpls map[string]string
	CSpec          *workflowgen.ServiceSpec
}

type wrkArgs struct {
	Name                string
	Package             string
	FrontendServiceName string
	Spec                *FrontendServiceSpec
	Imports             *gogen.Imports
}

type WorkloadGenerator struct {
	Outdir      string
	PackageName string
}

func NewWorkloadGenerator(outdir string, packageName string) *WorkloadGenerator {
	return &WorkloadGenerator{Outdir: outdir, PackageName: packageName}
}

func (g *WorkloadGenerator) GenerateModFile(module_name string) error {
	args := wrkArgs{}
	args.Name = module_name
	filename := g.Outdir + "/go.mod"
	err := gogen.ExecuteTemplateToFile("CeruleanWorkloadGenMod", modTemplate, args, filename)
	if err != nil {
		return err
	}
	cmd := exec.Command("go", "mod", "tidy")
	cmd.Dir = g.Outdir
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	log.Println(fmt.Sprintf("go mod tidy (%v)", cmd.Dir))

	err = cmd.Run()
	if err != nil {
		return err
	}
	log.Println(out.String())

	return nil
}

func (g *WorkloadGenerator) GenerateProcess(name string, feSpec *FrontendServiceSpec) error {
	args := wrkArgs{}
	args.Name = strings.Title(name)
	args.Spec = feSpec
	args.FrontendServiceName = workflowgen.ServiceIfaceName(feSpec.CSpec.Name)
	args.Package = g.PackageName
	filename := g.Outdir + "/workloadgen.go"
	args.Imports = gogen.NewImports(g.PackageName)
	args.Imports.AddPackages("workflow", "context", "time", "flag", "math/rand", "github.com/blueprint-uservices/blueprint/runtime/core/workload")
	return gogen.ExecuteTemplateToFile("CeruelanWorkloadGenProcess", wrkTemplate, args, filename)

}

var modTemplate = `module {{.Name}}

go 1.25.0

require workflow v0.0.0

replace workflow => ../workflow

replace github.com/blueprint-uservices/palette/runtime v0.0.0 => ../../../../runtime
`

var wrkTemplate = `// Workload generator generated for Blueprint using the Cerulean plugin
package {{.Package}}

{{.Imports}}

// Workload specific flags
var outfile = flag.String("outfile", "stats.csv", "Outfile where individual request information will be stored")
var duration = flag.String("duration", "1m", "Duration for which the workload should be run")
var tput = flag.Int64("tput", 1000, "Desired throughput")
// API specific flags
{{range $_, $f := .Spec.CSpec.APIConfigs -}}
var flag_{{$f.Name}} = flag.Int("{{$f.Name}}", 0, "Proportion for {{$f.Name}}")
{{end}}

func GenData(length int) []byte {
	res := make([]byte, length)
	rand.Read(res)
	return res
}

type WorkloadProcess interface {
	ImplementsRunWorkload(ctx context.Context) error
}

type workloadImpl struct {
	WorkloadProcess

	frontend workflow.{{.FrontendServiceName}}
}

func New{{.Name}}(ctx context.Context, frontend workflow.{{.FrontendServiceName}}) (WorkloadProcess, error){
	w := &workloadImpl{frontend: frontend}
	return w, nil	
}

type FnType func() error

func statWrapper(fn FnType) workload.Stat {
	start := time.Now()
	err := fn()
	duration := time.Since(start)
	s := workload.Stat{}
	s.Start = start.UnixNano()
	s.Duration = duration.Nanoseconds()
	s.IsError = (err != nil)
	return s
}

{{$cspec := .Spec}}
{{range $_, $f := .Spec.CSpec.APIConfigs}}
func (w *workloadImpl) Run{{$f.Name}}(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.{{$f.Name}}(ctx, data)

		return err
	})
}
{{end}}

func (w *workloadImpl) Run(ctx context.Context) error {
	wrk := workload.NewWorkload()
	// Configure the workload with the client side generators for the various APIs and their respective proportions
	{{range $_, $f := .Spec.CSpec.APIConfigs}}
	if *flag_{{$f.Name}} != 0 {
		wrk.AddAPI("{{$f.Name}}", w.Run{{$f.Name}}, *flag_{{$f.Name}})
	}
	{{end}}
	// Initialize the engine
	engine, err := workload.NewEngine(*outfile, *tput, *duration, wrk)
	if err != nil {
		return err
	}
	// Run the workload
	engine.RunOpenLoop(ctx)
	// Print statistics from the workload
	return engine.PrintStats()
}

func (w * workloadImpl) ImplementsRunWorkload(ctx context.Context) error {
    return nil
}
`
