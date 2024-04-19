package palette

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/blueprint"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/coreplugins/pointer"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/ir"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/golang/gocode"
	"github.com/blueprint-uservices/palette/plugins/palette/benchmark"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"github.com/blueprint-uservices/palette/plugins/palette/workflowgen"
	"github.com/blueprint-uservices/palette/plugins/palette/workflowspec"
	"golang.org/x/exp/slog"
)

func CreateWorkflow(spec wiring.WiringSpec, topo *topology.Topology, output_dir string, pkgName string, module_name string) ([]string, error) {
	msgsize := 64
	resultsize := 64
	var service_names []string
	B, err := benchmark.NewBenchmark("bmark.csv")
	if err != nil {
		return service_names, err
	}
	G := workflowgen.NewGenerator(output_dir, pkgName)
	all_services := make(map[string]*workflowgen.ServiceSpec)
	for _, service := range topo.Services {
		spec := &workflowgen.ServiceSpec{}
		has_outcalls := false
		dependencies := make(map[string]bool)
		api_configs := make(map[string]workflowgen.APIInfo)
		for _, api := range service.APIs {
			configs := B.FindMatchingConfigs(api.Exec)
			outcalls := []workflowgen.Outcall{}
			for _, outcall := range api.Outcalls {
				has_outcalls = true
				dependencies[outcall.ServiceName] = true
				o := workflowgen.Outcall{}
				o.APIName = strings.Title(outcall.APIName)
				o.ServiceName = outcall.ServiceName
				o.Probability = outcall.Probability
				o.MsgSize = int64(msgsize)
				outcalls = append(outcalls, o)
			}
			apiInfo := workflowgen.APIInfo{}
			apiInfo.Configs = configs
			apiInfo.Name = strings.Title(api.Name)
			apiInfo.Outcalls = outcalls
			apiInfo.MsgSize = int64(msgsize)
			apiInfo.ResultSize = int64(resultsize)
			api_configs[api.Name] = apiInfo
		}
		all_services[service.Name] = spec
		spec.Dependencies = dependencies
		spec.APIConfigs = api_configs
		spec.Name = service.Name
		spec.HasOutcalls = has_outcalls
	}
	for name, spec := range all_services {
		slog.Info(fmt.Sprintf("Generating workflow specification for %s", name))
		err := G.Generate(spec)
		if err != nil {
			return service_names, err
		}
	}
	err = G.GenerateModFile(module_name)
	if err != nil {
		return service_names, err
	}
	dynSpec, err := initDynamicWorkflow(output_dir)
	if err != nil {
		return service_names, err
	}
	for name, service_spec := range all_services {
		slog.Info(fmt.Sprintf("Instantiating workflow service %s", name))
		serviceType := workflowgen.ServiceIfaceName(name)
		var args []string
		for d := range service_spec.Dependencies {
			args = append(args, d)
		}
		updated_name := addServiceToSpec(spec, dynSpec, pkgName, name, serviceType, args...)
		service_names = append(service_names, updated_name)

	}
	return service_names, nil
}

func initDynamicWorkflow(srcDir string) (*workflowspec.DynamicWorkflowSpec, error) {
	mydir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	workflowpath := filepath.Clean(filepath.Join(mydir, srcDir))
	return workflowspec.NewDynamicWorkflowSpec(workflowpath)
}

var strtype = &gocode.BasicType{Name: "string"}

func addServiceToSpec(spec wiring.WiringSpec, dynSpec *workflowspec.DynamicWorkflowSpec, pkgName, serviceName, serviceType string, serviceArgs ...string) string {
	handlerName := serviceName + ".handler"
	spec.Define(handlerName, &dynamicWorkflowHandler{}, func(ns wiring.Namespace) (ir.IRNode, error) {
		// Create the IR node for the handler
		handler := &dynamicWorkflowHandler{}
		handler.Spec = dynSpec
		if err := handler.Init(pkgName, serviceName, serviceType); err != nil {
			return nil, err
		}

		constructorArgs := handler.ServiceInfo.Constructor.Arguments[1:]
		if len(constructorArgs) != len(serviceArgs) {
			return nil, blueprint.Errorf("mismatched constructor arguments for %s, expect %v, got %v", serviceName, handler.ServiceInfo.Constructor, serviceArgs)
		}

		handler.Args = make([]ir.IRNode, len(constructorArgs))
		for i, arg := range constructorArgs {
			if arg.Type.Equals(strtype) && spec.GetDef(serviceArgs[i]) == nil {
				handler.Args[i] = &ir.IRValue{Value: serviceArgs[i]}
			} else {
				if err := ns.Get(serviceArgs[i], &handler.Args[i]); err != nil {
					return nil, err
				}
			}
		}

		return handler, nil
	})

	ptr := pointer.CreatePointer[*dynamicWorkflowNode](spec, serviceName, handlerName)

	// Add a "service.client" node for convenience
	clientName := serviceName + ".client"
	clientNext := ptr.AddSrcModifier(spec, clientName)
	spec.Define(clientName, &dynamicWorkflowClient{}, func(ns wiring.Namespace) (ir.IRNode, error) {
		client := &dynamicWorkflowClient{}
		client.Spec = dynSpec
		if err := client.Init(pkgName, clientName, serviceType); err != nil {
			return nil, err
		}
		return client, ns.Get(clientNext, &client.Wrapped)
	})
	return serviceName
}
