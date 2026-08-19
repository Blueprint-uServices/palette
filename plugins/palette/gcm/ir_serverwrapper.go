package gcm

import (
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/blueprint"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/coreplugins/service"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/ir"
	"github.com/blueprint-uservices/blueprint/plugins/golang"
	"github.com/blueprint-uservices/blueprint/plugins/golang/gocode"
	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
)

type GCMServerWrapper struct {
	golang.Service
	golang.Instantiable
	golang.GeneratesFuncs

	InstanceName  string
	outputPackage string
	Wrapped       golang.Service
}

func (node *GCMServerWrapper) Name() string {
	return node.InstanceName
}

func (node *GCMServerWrapper) String() string {
	return node.Name() + " = GCMServerWrapper(" + node.Wrapped.Name() + ")"
}

func (node *GCMServerWrapper) ImplementsGolangNode() {}

func (node *GCMServerWrapper) ImplementsGolangService() {}

func newGCMServerWrapper(name string, wrapped golang.Service) (*GCMServerWrapper, error) {
	node := &GCMServerWrapper{}
	node.InstanceName = name
	node.outputPackage = "gcm"
	node.Wrapped = wrapped
	return node, nil
}

func (node *GCMServerWrapper) genInterface(ctx ir.BuildContext) (*gocode.ServiceInterface, error) {
	iface, err := golang.GetGoInterface(ctx, node.Wrapped)
	if err != nil {
		return nil, err
	}

	module_ctx, valid := ctx.(golang.ModuleBuilder)
	if !valid {
		return nil, blueprint.Errorf("GCMServerWrapper expected build context to be a ModuleBuilder, got %v", ctx)
	}

	i := gocode.CopyServiceInterface(fmt.Sprintf("%v_GCMServerWrapperInterface", iface.BaseName), module_ctx.Info().Name+"/"+node.outputPackage, iface)

	for name, method := range i.Methods {
		method.AddArgument(gocode.Variable{Name: "causalbaggage", Type: &gocode.Map{KeyType: &gocode.BasicType{Name: "string"}, ValueType: &gocode.BasicType{Name: "float64"}}})
		i.Methods[name] = method
	}
	return i, nil
}

func (node *GCMServerWrapper) AddInstantiation(builder golang.NamespaceBuilder) error {
	if builder.Visited(node.InstanceName) {
		return nil
	}
	iface, err := golang.GetGoInterface(builder, node.Wrapped)
	if err != nil {
		return err
	}
	constructor := &gocode.Constructor{
		Package: builder.Module().Info().Name + "/" + node.outputPackage,
		Func: gocode.Func{
			Name: fmt.Sprintf("New_%v_GCMServerWrapper", iface.BaseName),
			Arguments: []gocode.Variable{
				{Name: "ctx", Type: &gocode.UserType{Package: "context", Name: "Context"}},
				{Name: "service", Type: iface},
			},
		},
	}
	return builder.DeclareConstructor(node.InstanceName, constructor, []ir.IRNode{node.Wrapped})
}

func (node *GCMServerWrapper) GenerateFuncs(builder golang.ModuleBuilder) error {
	wrapped_iface, err := golang.GetGoInterface(builder, node.Wrapped)
	if err != nil {
		return err
	}

	impl_iface, err := node.genInterface(builder)
	if err != nil {
		return err
	}
	return generateServerHandler(builder, wrapped_iface, impl_iface, node.outputPackage)
}

func (node *GCMServerWrapper) GetInterface(ctx ir.BuildContext) (service.ServiceInterface, error) {
	return node.genInterface(ctx)
}

func (node *GCMServerWrapper) AddInterfaces(builder golang.ModuleBuilder) error {
	iface, err := node.genInterface(builder)
	if err != nil {
		return err
	}
	err = generateClientSideInterfaces(builder, iface, node.outputPackage)
	if err != nil {
		return err
	}
	return node.Wrapped.AddInterfaces(builder)
}

func generateServerHandler(builder golang.ModuleBuilder, wrapped *gocode.ServiceInterface, impl *gocode.ServiceInterface, outputPackage string) error {
	pkg, err := builder.CreatePackage(outputPackage)
	if err != nil {
		return err
	}

	server := &serverArgs{
		Package:   pkg,
		Service:   wrapped,
		Impl:      impl,
		Name:      wrapped.BaseName + "_GCMServerWrapper",
		IfaceName: impl.Name,
		Imports:   gogen.NewImports(pkg.Name),
	}

	server.Imports.AddPackages("context", "github.com/blueprint-uservices/palette/runtime/gcm")

	slog.Info(fmt.Sprintf("Generating %v/%v", server.Package.PackageName, impl.Name))
	outputFile := filepath.Join(server.Package.Path, impl.Name+".go")
	return gogen.ExecuteTemplateToFile("PaletteGCM", serverTemplate, server, outputFile)
}

type serverArgs struct {
	Package   golang.PackageInfo
	Service   *gocode.ServiceInterface
	Impl      *gocode.ServiceInterface
	Name      string
	IfaceName string
	Imports   *gogen.Imports
}

func generateClientSideInterfaces(builder golang.ModuleBuilder, iface *gocode.ServiceInterface, outputPackage string) error {
	pkg, err := builder.CreatePackage(outputPackage)
	if err != nil {
		return err
	}

	server := &serverArgs{
		Package:   pkg,
		Impl:      iface,
		IfaceName: iface.Name,
		Imports:   gogen.NewImports(pkg.Name),
	}

	server.Imports.AddPackages("context")

	slog.Info(fmt.Sprintf("Generating %v/%v", server.Package.PackageName, iface.Name))

	outputFile := filepath.Join(server.Package.Path, iface.Name+".go")
	return gogen.ExecuteTemplateToFile("PaletteGCM", clientInterfaceTemplate, server, outputFile)
}

var serverTemplate = `// Blueprint: Auto-generated by Palette GCM plugin

package {{.Package.ShortName}}

{{.Imports}}

type {{.IfaceName}} interface {
	{{range $_, $f := .Impl.Methods -}}
	{{Signature $f}}
	{{end}}
}

type {{.Name}} struct {
	Service {{.Imports.NameOf .Service.UserType}}
}

func New_{{.Name}} (ctx context.Context, service {{.Imports.NameOf .Service.UserType}}) (*{{.Name}}, error) {
	handler := &{{.Name}}{}
	handler.Service = service
	return handler, nil
}

{{$service := .Service.Name -}}
{{$receiver := .Name -}}
{{range $_, $f := .Service.Methods}}
func (handler *{{$receiver}}) {{$f.Name -}} ({{ArgVarsAndTypes $f "ctx context.Context"}}, causalbaggage map[string]float64) ({{RetVarsAndTypes $f "err error"}}) {
	// An empty map does not survive every transport: protobuf encodes an empty
	// map<string,double> as an absent field, so gRPC delivers nil here where HTTP
	// delivers an allocated empty map. Assigning nil straight through leaves a
	// baggage whose first Set panics, so allocate when nothing arrived.
	gcm_causal_bag := gcm.NewCausalBaggage()
	if causalbaggage != nil {
		gcm_causal_bag.Context = causalbaggage
	}
	ctx = gcm.SetBaggage(ctx, gcm_causal_bag)
	return handler.Service.{{$f.Name}}({{ArgVars $f "ctx"}})
}
{{end}}
`

var clientInterfaceTemplate = ` // Blueprint: Auto-generated by Palette GCM plugin
package {{.Package.ShortName}}

{{.Imports}}

type {{.IfaceName}} interface {
	{{range $_, $f := .Impl.Methods -}}
	{{Signature $f}}
	{{end}}
}
`
