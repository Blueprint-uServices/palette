package specs

//var PFA = cmdbuilder.SpecOption{
//	Name:        "pfa",
//	Description: "Deploys each service from a topology file in a separate container with http, applies distributed tracing, samples work from the causal model",
//	Build:       makePFASpec,
//}
//
//func makePFASpec(spec wiring.WiringSpec) ([]string, error) {
//	palette.SetExecutionMode("pfa")
//	jaeger_collector := jaeger.Collector(spec, "jaeger")
//	var services []string
//	apply_defaults := func(spec wiring.WiringSpec, serviceName string) string {
//		services = append(services, serviceName)
//		opentelemetry.InstrumentWithoutClientSpans(spec, serviceName, jaeger_collector)
//		http.Deploy(spec, serviceName)
//		goproc.Deploy(spec, serviceName)
//		return linuxcontainer.Deploy(spec, serviceName)
//	}
//
//	log.Println("Parsing topology")
//	topo, err := topology.ParseTopology(*topo_file_ptr)
//	if err != nil {
//		return services, err
//	}
//	log.Println("Topology has ", len(topo.Services), "services")
//
//	log.Println("Creating workflow")
//	all_services, err := palette.CreateWorkflow(spec, topo, "./workflow", "workflow", "workflow", "servicea")
//	if err != nil {
//		return services, err
//	}
//	log.Println("Topology has ", len(all_services), "services")
//
//	for _, s := range all_services {
//		if s == "wlgen" {
//			services = append(services, s)
//			continue
//		}
//		updated_name := apply_defaults(spec, s)
//		services = append(services, updated_name)
//	}
//
//	return services, nil
//}
