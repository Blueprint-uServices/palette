package palette

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/blueprint"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/coreplugins/namespaceutil"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/coreplugins/pointer"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/ir"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
	"github.com/blueprint-uservices/palette/plugins/palette/benchmark"
	"github.com/blueprint-uservices/palette/plugins/palette/gcm"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"github.com/blueprint-uservices/palette/plugins/palette/workflowgen"
	"github.com/blueprint-uservices/palette/plugins/palette/workloadgen"
	"golang.org/x/exp/slog"
)

// getSanitizedServiceName removes unwanted suffixes from service names extracted from traces.
// It cleans up process names (e.g., "service_proc" -> "service") and OpenTelemetry identifiers.
func getSanitizedServiceName(s string) string {
	s = strings.ReplaceAll(s, "_proc", "")
	s = strings.ReplaceAll(s, "unknown_service:", "")
	return s
}

// getAPINameFromCausalNode extracts the API name from a causal node identifier.
// Causal node names follow the pattern "ServerServiceName_APIName", so this extracts the API name.
func getAPINameFromCausalNode(s string) string {
	s = strings.ReplaceAll(s, "Server", "")
	s = strings.Split(s, "_")[1]
	return s
}

// executionMode controls how services execute their APIs with outcalls.
// Supported modes: "concurrent" (parallel outcalls), "sequential" (serial outcalls), "pfa" (probabilistic finite automata)
var executionMode string = "concurrent"

// SetExecutionMode sets the global execution mode for service API implementations.
// Must be called before code generation.
// mode must be one of: "concurrent", "sequential", or "pfa"
func SetExecutionMode(mode string) error {
	if mode != "concurrent" && mode != "sequential" && mode != "pfa" {
		return errors.New("Unknown execution mode " + mode)
	}
	executionMode = mode
	return nil
}

// validateWorkloadMechanism checks if a workload mechanism string is valid.
// Valid mechanisms are "mmul" (matrix multiplication) and "sleep" (time-based delay).
func validateWorkloadMechanism(mechanism string) error {
	if mechanism != "mmul" && mechanism != "sleep" {
		return errors.New("Unknown workload mechanism: " + mechanism + ". Valid options are: mmul, sleep")
	}
	return nil
}

// cleanup removes any existing output directory and creates a fresh one.
// This ensures a clean slate for code generation.
func cleanup(output_dir string) error {
	// Cleanup artifacts from any previously existing runs
	err := os.RemoveAll(output_dir)
	if err != nil {
		return err
	}
	err = os.MkdirAll(output_dir, 0755)
	if err != nil {
		return err
	}
	return nil
}

// getServiceSpecs builds ServiceSpec objects for all services in the topology.
// It parses the topology, builds API configurations, and matches execution times to benchmark configurations.
// Returns a map of service names to their ServiceSpec objects.
func getServiceSpecs(topo *topology.Topology, B benchmark.Benchmark) map[string]*workflowgen.ServiceSpec {
	msgsize := 64
	resultsize := 64
	all_services := make(map[string]*workflowgen.ServiceSpec)
	for _, service := range topo.Services {
		service_name := getSanitizedServiceName(service.Name)
		slog.Info(fmt.Sprintf("Processing service %s", service_name))
		spec := &workflowgen.ServiceSpec{}
		has_outcalls := false
		dependencies := make(map[string]bool)
		api_configs := make(map[string]workflowgen.APIInfo)
		has_concurrent_states := false
		has_transitions := false
		for _, api := range service.APIs {
			slog.Info(fmt.Sprintf("Finding config for %s with exec %.2f", api.Name, api.Exec))
			configs := B.FindMatchingConfigs(api.Exec)
			outcalls := []workflowgen.Outcall{}
			outcall_map := make(map[string]workflowgen.Outcall)
			for _, outcall := range api.Outcalls {
				has_outcalls = true
				outcall_service_name := getSanitizedServiceName(outcall.ServiceName)
				dependencies[outcall_service_name] = true
				o := workflowgen.Outcall{}
				o.APIName = strings.Title(outcall.APIName)
				o.ServiceName = outcall_service_name
				o.Probability = outcall.Probability
				o.MsgSize = int64(msgsize)
				outcalls = append(outcalls, o)
				outcall_map[outcall.ID] = o
			}
			apiInfo := workflowgen.APIInfo{}
			apiInfo.Configs = configs
			apiInfo.Name = strings.Title(api.Name)
			apiInfo.Outcalls = outcalls
			apiInfo.MsgSize = int64(msgsize)
			apiInfo.ResultSize = int64(resultsize)
			apiInfo.States = api.PFA
			apiInfo.OutcallMap = outcall_map
			for _, s := range apiInfo.States {
				if len(s.Transitions) > 0 {
					has_transitions = true
				}
				if s.IsConcurrent {
					has_concurrent_states = true
					break
				}
			}
			api_configs[api.Name] = apiInfo
		}
		all_services[service_name] = spec
		spec.Dependencies = dependencies
		spec.APIConfigs = api_configs
		spec.Name = service_name
		spec.HasOutcalls = has_outcalls
		spec.HasConcurrentStates = has_concurrent_states
		spec.HasTransitions = has_transitions
	}

	return all_services
}

// CreateGCMWorkflow generates a complete microservice system with GCM-based latency prediction.
// It:
// 1. Creates service implementations with GCM causal model annotations
// 2. Wraps services with causal baggage propagation
// 3. Generates workload clients
// Parameters:
// - spec: Blueprint wiring specification to populate
// - topo: The system topology defining services and APIs
// - gcmInfo: GCM model parameters for latency prediction
// - output_dir: Directory for generated code
// - pkgName: Package name for generated code
// - module_name: Go module name
// - workload_service: The service to generate workload for
// - workload_mechanism: "mmul" or "sleep" for work generation
// Returns a list of generated service names and any error.
func CreateGCMWorkflow(spec wiring.WiringSpec, topo *topology.Topology, gcmInfo *topology.GCMInfo, output_dir string, pkgName string, module_name string, workload_service string, workload_mechanism string) ([]string, error) {
	var service_names []string

	// Validate workload mechanism early
	if err := validateWorkloadMechanism(workload_mechanism); err != nil {
		return service_names, err
	}

	err := cleanup(output_dir)
	if err != nil {
		return service_names, err
	}

	var B benchmark.Benchmark

	if workload_mechanism == "mmul" {
		slog.Info("Generating benchmark file if required")
		B, err = benchmark.NewMMulBenchmark("bmark.csv")
		if err != nil {
			return service_names, err
		}
		slog.Info("MMulBenchmark file generation complete")

	} else if workload_mechanism == "sleep" {
		B, err = benchmark.NewSleepBenchmark()
		if err != nil {
			return service_names, err
		}
	}

	all_services := getServiceSpecs(topo, B)
	info_map := make(map[string]*topology.GCMServiceInfo)
	for _, s := range gcmInfo.Services {
		service_name := getSanitizedServiceName(s.Name)
		info_map[service_name] = &s
	}
	G := workflowgen.NewGCMGenerator(output_dir, pkgName)

	for name, spec := range all_services {
		slog.Info(fmt.Sprintf("Generating workflow specification for %s", name))
		info := info_map[name]
		err := G.Generate(spec, info, executionMode, workload_mechanism)
		if err != nil {
			return service_names, err
		}
	}

	err = G.GenerateModFile(module_name)
	if err != nil {
		return service_names, err
	}

	workload_service = getSanitizedServiceName(workload_service)

	slog.Info(fmt.Sprintf("Generating workload specification for %s", workload_service))
	wlservices, err := CreateWorkload(spec, all_services[workload_service], "workloadgen", "workloadgen")
	if err != nil {
		return service_names, err
	}
	service_names = append(service_names, wlservices...)
	for name, service_spec := range all_services {
		slog.Info(fmt.Sprintf("Instantiating workflow service %s", name))
		serviceType := workflowgen.ServiceIfaceName(name)
		var args []string
		for d := range service_spec.Dependencies {
			args = append(args, d)
		}
		updated_name := addServiceToSpec(spec, service_spec, pkgName, name, serviceType, output_dir, args...)
		service_names = append(service_names, updated_name)
		gcm.Instrument(spec, name)

	}
	return service_names, nil
}

// CreateWorkflow generates a complete microservice system using PFA or concurrent/sequential execution.
// It:
// 1. Creates service implementations based on the execution mode (PFA/concurrent/sequential)
// 2. Generates workload clients
// 3. Wires services together with their dependencies
// Parameters:
// - spec: Blueprint wiring specification to populate
// - topo: The system topology defining services and APIs
// - output_dir: Directory for generated code
// - pkgName: Package name for generated code
// - module_name: Go module name
// - workload_service: The service to generate workload for
// - workload_mechanism: "mmul" or "sleep" for work generation
// Returns a list of generated service names and any error.
func CreateWorkflow(spec wiring.WiringSpec, topo *topology.Topology, output_dir string, pkgName string, module_name string, workload_service string, workload_mechanism string) ([]string, error) {
	var service_names []string
	
	// Validate workload mechanism early
	if err := validateWorkloadMechanism(workload_mechanism); err != nil {
		return service_names, err
	}
	
	err := cleanup(output_dir)
	if err != nil {
		return service_names, err
	}

	var B benchmark.Benchmark

	if workload_mechanism == "mmul" {
		slog.Info("Generating benchmark file if required")
		B, err = benchmark.NewMMulBenchmark("bmark.csv")
		if err != nil {
			return service_names, err
		}
		slog.Info("MMulBenchmark file generation complete")

	} else if workload_mechanism == "sleep" {
		B, err = benchmark.NewSleepBenchmark()
		if err != nil {
			return service_names, err
		}
	}

	G := workflowgen.NewGenerator(output_dir, pkgName)
	all_services := getServiceSpecs(topo, B)
	for name, spec := range all_services {
		slog.Info(fmt.Sprintf("Generating workflow specification for %s", name))
		var err error
		if executionMode == "concurrent" {
			err = G.Generate(spec, workload_mechanism)
		} else if executionMode == "sequential" {
			err = G.GenerateSequential(spec, workload_mechanism)
		} else if executionMode == "pfa" {
			err = G.GeneratePFA(spec, workload_mechanism)
		}
		if err != nil {
			return service_names, err
		}
	}

	err = G.GenerateModFile(module_name)
	if err != nil {
		return service_names, err
	}

	workload_service = getSanitizedServiceName(workload_service)

	slog.Info(fmt.Sprintf("Generating workload specification for %s", workload_service))
	wlservices, err := CreateWorkload(spec, all_services[workload_service], "workloadgen", "workloadgen")
	if err != nil {
		return service_names, err
	}
	service_names = append(service_names, wlservices...)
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

// CreateWorkload generates a workload generator (client) process that calls service APIs.
// It creates a separate Go process that acts as the frontend, invoking the main service workflow.
// Parameters:
// - spec: Blueprint wiring specification to populate
// - service_spec: The specification of the service that will be called
// - output_dir: Directory for generated workload code
// - pkgName: Package name for generated workload code
// Returns a list of generated process names and any error.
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

	wlgen_name := "wlgen"

	err = wrk_g.GenerateProcess(wlgen_name, feSpec)
	if err != nil {
		return services, err
	}

	err = wrk_g.GenerateModFile("workloadgen")
	if err != nil {
		return services, err
	}

	wlgen := addWorkloadToSpec(spec, wlgen_name, service_spec.Name)
	services = append(services, wlgen)

	return services, nil
}

// addServiceToSpec adds a service to the Blueprint wiring specification.
// It creates both a handler (service implementation) and a client interface,
// and wires the service with its dependencies.
// Parameters:
// - spec: Blueprint wiring specification to populate
// - dynSpec: The service specification containing configuration
// - pkgName: Package name for generated code
// - serviceName: Name of the service
// - serviceType: Interface name for the service
// - output_dir: Directory containing generated service code
// - serviceArgs: Names of dependent services to inject
// Returns the service name for reference.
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

// addWorkloadToSpec adds a workload generator to the Blueprint wiring specification.
// It creates a separate process that generates workload (API calls) to the main service.
// Parameters:
// - spec: Blueprint wiring specification to populate
// - name: Name of the workload generator
// - dependency: Name of the service that the workload will call
// Returns the workload generator name.
func addWorkloadToSpec(spec wiring.WiringSpec, name string, dependency string) string {

	procName := name + ".proc"
	wlgenName := name

	component := &workflowgen.ServiceSpec{}
	dependencies := make(map[string]bool)
	dependencies[dependency] = true
	component.Dependencies = dependencies
	component.HasOutcalls = true
	component.Name = name
	methods := make(map[string]workflowgen.APIInfo)
	fn := workflowgen.APIInfo{}
	fn.Name = "ImplementsRunWorkload"
	fn.MsgSize = 64
	fn.ResultSize = 64
	methods["ImplementsRunWorkload"] = fn
	component.APIConfigs = methods

	// Define the service
	addServiceToSpec(spec, component, "workloadgen", wlgenName, "WorkloadProcess", "workloadgen", dependency)

	// Wrap the service in a process
	goproc.CreateProcess(spec, procName, wlgenName)

	// Define the workload gen node
	spec.Define(wlgenName, &dynamicWorkloadGenerator{}, func(namespace wiring.Namespace) (ir.IRNode, error) {
		w := newWorkloadGenerator(wlgenName, procName)

		wlgenNamespace, err := namespaceutil.InstantiateNamespace(namespace, &dynamicWlgen{w})
		if err != nil {
			return nil, err
		}

		if err := wlgenNamespace.Get(procName, &w.ProcNode); err != nil {
			return nil, err
		}

		return w, nil
	})

	return wlgenName
}

// dynamicWlgen wraps a dynamicWorkloadGenerator to be used as a namespace handler.
// It allows the workload generator to hook into the Blueprint compilation process.
type dynamicWlgen struct {
	*dynamicWorkloadGenerator
}

// Accepts determines whether this namespace handler should process a given node type.
// It returns true if the node is a process matching the workload generator's process name.
// Implements [wiring.NamespaceHandler]
func (w *dynamicWlgen) Accepts(nodeType any) bool {
	proc, isProcNode := nodeType.(*goproc.Process)
	return isProcNode && proc.InstanceName == w.ProcName
}

// AddEdge is called when the namespace handler encounters an edge in the IR graph.
// For the workload generator, edges are ignored as they don't affect its functionality.
// Implements [wiring.NamespaceHandler]
func (w *dynamicWlgen) AddEdge(name string, edge ir.IRNode) error {
	// Ignore
	return nil
}

// AddNode processes an IR node in the namespace.
// It extracts the process node representing the workload generator.
// Implements [wiring.NamespaceHandler]
func (w *dynamicWlgen) AddNode(name string, node ir.IRNode) error {
	proc, isProcNode := node.(*goproc.Process)
	if !isProcNode {
		return blueprint.Errorf("Unexpected node %v = %v", name, node)
	} else if proc.InstanceName != w.WorkloadName {
		return blueprint.Errorf("Unexpected process %v != %v", proc.InstanceName, w.WorkloadName)
	} else if w.ProcNode != nil {
		return blueprint.Errorf("Unexpected duplicate workload proc %v", node)
	} else {
		w.ProcNode = proc
		return nil
	}
}
