package palette

import (
	"fmt"
	"os"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/coreplugins/pointer"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/ir"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/palette/plugins/palette/benchmark"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"github.com/blueprint-uservices/palette/plugins/palette/workflowgen"
	"github.com/blueprint-uservices/palette/plugins/palette/workloadgen"
	"golang.org/x/exp/slog"
)

func CreateWorkflow(spec wiring.WiringSpec, topo *topology.Topology, output_dir string, pkgName string, module_name string) ([]string, error) {
	msgsize := 64
	resultsize := 64
	var service_names []string
	// Cleanup artifacts from any previously existing runs
	err := os.RemoveAll(output_dir)
	if err != nil {
		return service_names, err
	}
	err = os.MkdirAll(output_dir, 0755)
	if err != nil {
		return service_names, err
	}
	slog.Info("Generating benchmark file if required")
	B, err := benchmark.NewBenchmark("bmark.csv")
	if err != nil {
		return service_names, err
	}
	slog.Info("Benchmark file generation complete")
	G := workflowgen.NewGenerator(output_dir, pkgName)
	all_services := make(map[string]*workflowgen.ServiceSpec)
	for _, service := range topo.Services {
		slog.Info(fmt.Sprintf("Processing service %s", service.Name))
		spec := &workflowgen.ServiceSpec{}
		has_outcalls := false
		dependencies := make(map[string]bool)
		api_configs := make(map[string]workflowgen.APIInfo)
		for _, api := range service.APIs {
			slog.Info(fmt.Sprintf("Finding config for %s with exec %.2f", api.Name, api.Exec))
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
	for name, service_spec := range all_services {
		slog.Info(fmt.Sprintf("Instantiating workflow service %s", name))
		serviceType := workflowgen.ServiceIfaceName(name)
		var args []string
		for d := range service_spec.Dependencies {
			args = append(args, d)
		}
		updated_name := addServiceToSpec(spec, service_spec, pkgName, name, serviceType, output_dir, args...)
		service_names = append(service_names, updated_name)

	}
	return service_names, nil
}

func CreateWorkload(spec wiring.WiringSpec, service_spec *workflowgen.ServiceSpec, output_dir string, pkgName string) ([]string, error) {
	var services []string
	// Cleanup artifacts from any previously existing runs
	err := os.RemoveAll(output_dir)
	if err != nil {
		return services, err
	}
	err = os.MkdirAll(output_dir, 0755)
	if err != nil {
		return services, err
	}
	wrk_g := workloadgen.NewWorkloadGenerator(output_dir, pkgName)
	feSpec := &workloadgen.FrontendServiceSpec{}
	feSpec.CSpec = service_spec

	err = wrk_g.GenerateProcess(feSpec)
	if err != nil {
		return services, err
	}

	err = wrk_g.GenerateModFile("workloadgen")
	if err != nil {
		return services, err
	}

	return services, nil
}

func addServiceToSpec(spec wiring.WiringSpec, dynSpec *workflowgen.ServiceSpec, pkgName, serviceName, serviceType, output_dir string, serviceArgs ...string) string {
	handlerName := serviceName + ".handler"
	spec.Define(handlerName, &dynamicWorkflowHandler{}, func(ns wiring.Namespace) (ir.IRNode, error) {
		// Create the IR node for the handler
		handler := &dynamicWorkflowHandler{}
		handler.Spec = dynSpec
		if err := handler.Init(pkgName, serviceName, serviceType, output_dir); err != nil {
			return nil, err
		}

		// Derive constructorArgs from spec dependencies

		handler.Args = make([]ir.IRNode, len(dynSpec.Dependencies))
		i := 0
		ordered_deps := workflowgen.OrderDependencies(dynSpec.Dependencies)
		for _, arg := range ordered_deps {
			if err := ns.Get(arg, &handler.Args[i]); err != nil {
				return nil, err
			}
			i++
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
		if err := client.Init(pkgName, clientName, serviceType, output_dir); err != nil {
			return nil, err
		}
		return client, ns.Get(clientNext, &client.Wrapped)
	})
	return serviceName
}
