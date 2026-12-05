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

func getSanitizedServiceName(s string) string {
	s = strings.ReplaceAll(s, "unknown_service:", "")
	s = strings.TrimSuffix(s, "_proc")
	s = strings.TrimSuffix(s, "_process")
	return strings.ToLower(s)
}

func getAPINameFromCausalNode(s string) string {
	s = strings.ReplaceAll(s, "Server", "")
	s = strings.Split(s, "_")[1]
	return s
}

var executionMode string = "concurrent"

func SetExecutionMode(mode string) error {
	if mode != "concurrent" && mode != "sequential" && mode != "pfa" {
		return errors.New("Unknown execution mode " + mode)
	}
	executionMode = mode
	return nil
}

func validateWorkloadMechanism(mechanism string) error {
	if mechanism != "mmul" && mechanism != "mmul_noalloc" && mechanism != "sleep" {
		return errors.New("Unknown workload mechanism: " + mechanism + ". Valid options are: mmul, mmul_noalloc, sleep")
	}
	return nil
}

func validateNoiseMechanism(mechanism string) error {
	if mechanism != "gaussian" && mechanism != "none" && mechanism != "empirical" {
		return errors.New("Unknown noise mechanism: " + mechanism + ". Valid options are: gaussian, none, empirical")
	}
	return nil
}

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

func getServiceSpecs(topo *topology.Topology, B benchmark.Benchmark, traceIntervention bool, traceLocalCalls bool) map[string]*workflowgen.ServiceSpec {
	msgsize := 64
	resultsize := 64
	all_services := make(map[string]*workflowgen.ServiceSpec)
	// each API's service before any merge
	original := make(map[string]string)
	for _, service := range topo.Services {
		for _, api := range service.APIs {
			original[api.ID] = service.Name
			if api.Origin != "" {
				original[api.ID] = api.Origin
			}
		}
	}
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
				o := workflowgen.Outcall{}
				o.APIName = outcall.APIName
				o.ServiceName = outcall_service_name
				o.Probability = outcall.Probability
				o.MsgSize = int64(msgsize)
				o.InjectOverhead = outcall.InjectOverhead
				if outcall_service_name == service_name {
					// The callee lives in this same service so it's a direct method call
					o.IsLocal = true
					if traceIntervention && outcall.Origin != "" {
						o.OriginIface = workflowgen.ServiceIfaceName(getSanitizedServiceName(outcall.Origin))
					}
					if traceLocalCalls && outcall.Origin == "" {
						own, ok := original[outcall.ID]
						if !ok {
							own = service.Name
						}
						o.OwnIface = workflowgen.ServiceIfaceName(getSanitizedServiceName(own))
					}
				} else {
					dependencies[outcall_service_name] = true
				}
				outcalls = append(outcalls, o)
				outcall_map[outcall.ID] = o
			}
			apiInfo := workflowgen.APIInfo{}
			apiInfo.Configs = configs
			apiInfo.Name = api.Name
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
				}
			}
			api_configs[api.Name] = apiInfo
		}
		all_services[service_name] = spec
		spec.Dependencies = dependencies
		spec.APIConfigs = api_configs
		spec.Name = service_name
		spec.FullName = service.FullName
		spec.HasOutcalls = has_outcalls
		spec.HasConcurrentStates = has_concurrent_states
		spec.HasTransitions = has_transitions
	}

	return all_services
}

func CreateGCMWorkflow(spec wiring.WiringSpec, topo *topology.Topology, gcmInfo *topology.GCMInfo, output_dir string, pkgName string, module_name string, workload_service string, workload_mechanism string, noise_mechanism string) ([]string, error) {
	var service_names []string

	// Validate workload mechanism early
	if err := validateWorkloadMechanism(workload_mechanism); err != nil {
		return service_names, err
	}
	if err := validateNoiseMechanism(noise_mechanism); err != nil {
		return service_names, err
	}

	err := cleanup(output_dir)
	if err != nil {
		return service_names, err
	}

	var B benchmark.Benchmark

	if workload_mechanism == "mmul" || workload_mechanism == "mmul_noalloc" {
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

	all_services := getServiceSpecs(topo, B, false, false)
	info_map := make(map[string]*topology.GCMServiceInfo)
	for _, s := range gcmInfo.Services {
		service_name := getSanitizedServiceName(s.Name)
		info_map[service_name] = &s
	}
	G := workflowgen.NewGCMGenerator(output_dir, pkgName)

	for name, spec := range all_services {
		slog.Info(fmt.Sprintf("Generating workflow specification for %s", name))
		info := info_map[name]
		err := G.Generate(spec, info, gcmInfo.Overheads, executionMode, workload_mechanism, noise_mechanism)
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

// CreateCompositeWorkflow generates a workflow specification for a given topology and GCM information,
// implementing services as PFAs with GCM-based work prediction
func CreateCompositeWorkflow(spec wiring.WiringSpec, topo *topology.Topology, gcmInfo *topology.GCMInfo, output_dir string, pkgName string, module_name string, workload_service string, workload_mechanism string, noise_mechanism string) ([]string, error) {
	var service_names []string

	// Validate workload mechanism early
	if err := validateWorkloadMechanism(workload_mechanism); err != nil {
		return service_names, err
	}
	if err := validateNoiseMechanism(noise_mechanism); err != nil {
		return service_names, err
	}

	err := cleanup(output_dir)
	if err != nil {
		return service_names, err
	}

	var B benchmark.Benchmark

	if workload_mechanism == "mmul" || workload_mechanism == "mmul_noalloc" {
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

	all_services := getServiceSpecs(topo, B, false, false)
	info_map := make(map[string]*topology.GCMServiceInfo)
	for _, s := range gcmInfo.Services {
		service_name := getSanitizedServiceName(s.Name)
		info_map[service_name] = &s
	}
	G := workflowgen.NewCompositeGenerator(output_dir, pkgName)

	for name, spec := range all_services {
		slog.Info(fmt.Sprintf("Generating workflow specification for %s", name))
		info := info_map[name]
		err := G.Generate(spec, info, gcmInfo.Overheads, workload_mechanism, noise_mechanism)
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

// CreateStateCompositeWorkflow is CreateCompositeWorkflow with state-level
// causal models: each PFA state samples its cost, and each API its work, from
func CreateStateCompositeWorkflow(spec wiring.WiringSpec, topo *topology.Topology, stateInfo *topology.GCMStateInfo, output_dir string, pkgName string, module_name string, workload_service string, workload_mechanism string, noise_mechanism string, chainTransitions bool, chainExecs bool, traceIntervention bool, traceLocalCalls bool, correction string, recordWork bool, callLatency string) ([]string, error) {
	var service_names []string

	// Validate workload mechanism early
	if err := validateWorkloadMechanism(workload_mechanism); err != nil {
		return service_names, err
	}
	if err := validateNoiseMechanism(noise_mechanism); err != nil {
		return service_names, err
	}

	err := cleanup(output_dir)
	if err != nil {
		return service_names, err
	}

	var B benchmark.Benchmark

	if workload_mechanism == "mmul" || workload_mechanism == "mmul_noalloc" {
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

	all_services := getServiceSpecs(topo, B, traceIntervention, traceLocalCalls)
	info_map := make(map[string]*topology.GCMStateServiceInfo)
	for i := range stateInfo.Services {
		info_map[getSanitizedServiceName(stateInfo.Services[i].Name)] = &stateInfo.Services[i]
	}
	G := workflowgen.NewStateCompositeGenerator(output_dir, pkgName)
	G.ChainTransitions = chainTransitions
	G.ChainExecs = chainExecs
	G.SlowShare = stateInfo.SlowShare
	switch correction {
	case "live":
	case "static": // params are read at startup (gcm.LoadParam), not compiled in
		G.Recalibrated = true
	default:
		return service_names, fmt.Errorf("correction %q: want live or static", correction)
	}
	G.RecordWork = recordWork
	switch callLatency {
	case "reported":
	case "wall":
		if G.Recalibrated {
			return service_names, fmt.Errorf("call_latency wall: static correction is defined over reported model latencies")
		}
		G.WallClock = true
	case "overhead": // static correction already adds the learned overhead
		G.AddOverhead = !G.Recalibrated
	default:
		return service_names, fmt.Errorf("call_latency %q: want reported, wall or overhead", callLatency)
	}

	for name, spec := range all_services {
		slog.Info(fmt.Sprintf("Generating workflow specification for %s", name))
		err := G.Generate(spec, info_map[name], stateInfo.Overheads, workload_mechanism, noise_mechanism)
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

func CreateWorkflow(spec wiring.WiringSpec, topo *topology.Topology, output_dir string, pkgName string, module_name string, workload_service string, workload_mechanism string) ([]string, error) {
	var service_names []string

	// Validate workload mechanism early
	if err := validateWorkloadMechanism(workload_mechanism); err != nil {
		return service_names, err
	}
	if workload_mechanism == "mmul_noalloc" { // its templates do fixed-size multiplies, not the GCM's timed work
		return service_names, errors.New("workload mechanism mmul_noalloc needs a GCM composite")
	}

	err := cleanup(output_dir)
	if err != nil {
		return service_names, err
	}

	var B benchmark.Benchmark

	if workload_mechanism == "mmul" || workload_mechanism == "mmul_noalloc" {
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
	all_services := getServiceSpecs(topo, B, false, false)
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

type dynamicWlgen struct {
	*dynamicWorkloadGenerator
}

// Implements [wiring.NamespaceHandler]
func (w *dynamicWlgen) Accepts(nodeType any) bool {
	proc, isProcNode := nodeType.(*goproc.Process)
	return isProcNode && proc.InstanceName == w.ProcName
}

// Implements [wiring.NamespaceHandler]
func (w *dynamicWlgen) AddEdge(name string, edge ir.IRNode) error {
	// Ignore
	return nil
}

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
