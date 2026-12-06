package palette

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/golang/gocode"
	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
	"github.com/blueprint-uservices/palette/plugins/palette/storage"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"github.com/blueprint-uservices/palette/plugins/palette/workflowgen"
)

const backendPackage = "github.com/blueprint-uservices/blueprint/runtime/core/backend"

// IsStorageAdapter reports whether an emitted service represents a native datastore.
func IsStorageAdapter(name string) bool { return strings.HasPrefix(name, storage.AdapterPrefix) }

type storageWiring struct {
	wiring.WiringSpec
	options storage.Options
}

// WithStorageRealizations configures the storage choices for a Palette workflow.
// The returned wiring spec forwards Blueprint definitions to the supplied spec.
func WithStorageRealizations(spec wiring.WiringSpec, options storage.Options) wiring.WiringSpec {
	return &storageWiring{WiringSpec: spec, options: options}
}

func planStorage(spec wiring.WiringSpec, topo *topology.Topology) (storage.Plan, error) {
	config, ok := spec.(*storageWiring)
	if !ok {
		return storage.Plan{}, nil
	}
	plan, err := storage.Resolve(topo, config.options)
	if err != nil {
		return storage.Plan{}, err
	}
	for _, service := range topo.Services {
		if _, exists := plan.Adapters[getSanitizedServiceName(service.Name)]; exists {
			return storage.Plan{}, fmt.Errorf("generated storage adapter conflicts with service %q", service.Name)
		}
	}
	return plan, nil
}

func wireStorage(spec wiring.WiringSpec, plan storage.Plan, dir, pkg string, services []string) ([]string, error) {
	if len(plan.Adapters) == 0 {
		return services, nil
	}
	// Workload builds resolve the generated workflow module outside Palette's
	// Go workspace. Keep its Blueprint backend interfaces on the compiler's version.
	requirements := map[string]string{"github.com/blueprint-uservices/blueprint/runtime": "v0.0.0-20260810164039-83c6feca6c74"}
	for _, adapter := range plan.Adapters {
		for path, version := range adapter.Realizer.Modules {
			if previous, exists := requirements[path]; exists && previous != version {
				return services, fmt.Errorf("storage realizers require conflicting versions of %s", path)
			}
			requirements[path] = version
		}
	}
	modArgs := struct{ Requirements map[string]string }{Requirements: requirements}
	require, err := gogen.ExecuteTemplate("PaletteStorageRequirements", storageRequirementsTemplate, modArgs)
	if err != nil {
		return services, err
	}
	mod, err := os.OpenFile(filepath.Join(dir, "go.mod"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return services, err
	}
	_, writeErr := mod.WriteString(require)
	closeErr := mod.Close()
	if writeErr != nil {
		return services, writeErr
	}
	if closeErr != nil {
		return services, closeErr
	}
	for _, name := range slices.Sorted(maps.Keys(plan.Adapters)) {
		adapter := plan.Adapters[name]
		if err := generateStorageAdapter(adapter, dir, pkg); err != nil {
			return services, err
		}
		node := adapter.Node
		if adapter.AutoBind {
			if spec.GetDef(node) != nil || spec.GetDef(node+".ctr") != nil {
				return services, fmt.Errorf("storage backend %q already exists; select it explicitly with node", node)
			}
			if wired := adapter.Realizer.Bind(spec, node); wired != node {
				return services, fmt.Errorf("storage realizer returned node %q, expected %q", wired, node)
			}
		}
		apis := make(map[string]workflowgen.APIInfo, len(adapter.Methods))
		for method := range adapter.Methods {
			apis[method] = workflowgen.APIInfo{Name: method}
		}
		service := &workflowgen.ServiceSpec{Name: name, FullName: name, APIConfigs: apis, Dependencies: adapter.Dependencies}
		dependency := typedWorkflowDependency{Node: node, Arg: gocode.Variable{
			Name: "backend", Type: &gocode.UserType{Package: backendPackage, Name: adapter.Realizer.Interface},
		}}
		services = append(services, addWorkflowService(spec, service, pkg, name, workflowgen.ServiceIfaceName(name), dir, []typedWorkflowDependency{dependency}))
	}
	return services, nil
}

type storageAdapterArgs struct {
	Dependencies   []workflowgen.DepField
	Package        string
	Imports        []string
	Name           string
	Interface      string
	Implementation string
	Backend        string
	Setup          []string
	Methods        map[string]storage.Method
}

func generateStorageAdapter(adapter *storage.Adapter, dir, pkg string) error {
	imports := map[string]bool{"context": true, backendPackage: true}
	for _, method := range adapter.Methods {
		for _, path := range method.Imports {
			imports[path] = true
		}
	}
	var dependencies []workflowgen.DepField
	for _, name := range workflowgen.OrderDependencies(adapter.Dependencies) {
		dependencies = append(dependencies, workflowgen.DepField{Name: name, Iface: workflowgen.ServiceIfaceName(name)})
	}
	iface := workflowgen.ServiceIfaceName(adapter.Name)
	args := storageAdapterArgs{
		Package: pkg, Imports: slices.Sorted(maps.Keys(imports)), Dependencies: dependencies,
		Name: workflowgen.ExportedName(adapter.Name), Interface: iface, Implementation: iface + "Impl",
		Backend: adapter.Realizer.Interface, Setup: adapter.Setup, Methods: adapter.Methods,
	}
	return gogen.ExecuteTemplateToFile("PaletteStorageAdapter", storageAdapterTemplate, args, filepath.Join(dir, adapter.Name+".go"))
}

var storageRequirementsTemplate = `
require (
	{{- range $path, $version := .Requirements}}
	{{$path}} {{$version}}
	{{- end}}
)
`

var storageAdapterTemplate = `// Blueprint: Storage adapter generated by Palette
package {{.Package}}

import (
	{{- range .Imports}}
	{{printf "%q" .}}
	{{- end}}
)

type {{.Interface}} interface {
	{{- range $name, $_ := .Methods}}
	{{$name}}(ctx context.Context, args []byte) ([]byte, error)
	{{- end}}
}

type {{.Implementation}} struct {
	backend backend.{{.Backend}}
	{{- range .Dependencies}}
	{{.Name}} {{.Iface}}
	{{- end}}
}

func New{{.Name}}(ctx context.Context{{range .Dependencies}}, {{.Name}} {{.Iface}}{{end}}, store backend.{{.Backend}}) ({{.Interface}}, error) {
	{{- range .Setup}}
	{{.}}
	{{- end}}
	return &{{.Implementation}}{backend: store{{range .Dependencies}}, {{.Name}}: {{.Name}}{{end}}}, nil
}

{{- range $name, $method := .Methods}}

func (handler *{{$.Implementation}}) {{$name}}(ctx context.Context, args []byte) ([]byte, error) {
	{{$method.Body}}
}
{{- end}}
`
