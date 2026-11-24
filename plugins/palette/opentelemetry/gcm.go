package opentelemetry

import (
	"strconv"
	"strings"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func generateSimpleCausalGraph(api *topology.API, serviceName string) {
	start_node := topology.CausalNode{}
	start_node.Name = api.Name + "_called"
	start_node.Service = serviceName

	end_node := topology.CausalNode{}
	end_node.Name = api.Name + "_latency"
	end_node.Service = serviceName

	exec_node := topology.CausalNode{}
	exec_node.Name = api.Name + "_local_exec"
	exec_node.Service = serviceName

	exec_end_link := topology.LinkInfo{}
	exec_end_link.Target = end_node.Name
	exec_node.Links = append(exec_node.Links, exec_end_link)

	var outcall_nodes []topology.CausalNode
	for _, outcall := range api.Outcalls {
		prob_node := topology.CausalNode{}
		prob_node.Name = outcall.ID + "_called"
		prob_node.Service = serviceName

		exec_prob_link := topology.LinkInfo{}
		exec_prob_link.Target = prob_node.Name // or call_node.Name
		exec_node.Links = append(exec_node.Links, exec_prob_link)

		prob_link := topology.LinkInfo{}
		prob_link.Target = prob_node.Name
		prob_link.IsProbabilityLink = true
		prob_link.Probability = float64(outcall.Probability)

		start_node.Links = append(start_node.Links, prob_link)

		call_node := topology.CausalNode{}
		call_node.Name = outcall.ID + "_call_latency"
		call_node.Service = serviceName

		prob_call_link := topology.LinkInfo{}
		prob_call_link.Target = call_node.Name
		prob_call_link.IsProbabilityLink = false
		prob_node.Links = append(prob_node.Links, prob_call_link)

		call_end_link := topology.LinkInfo{}
		call_end_link.Target = end_node.Name
		call_end_link.IsProbabilityLink = false
		call_node.Links = append(call_node.Links, call_end_link)

		outcall_nodes = append(outcall_nodes, prob_node, call_node)
	}
	// Add a causal link between start_node and end_node (although this is a no-brainer that the API needs to be called for it to produce any latency)
	start_end_link := topology.LinkInfo{}
	start_end_link.Target = end_node.Name
	start_node.Links = append(start_node.Links, start_end_link)

	api.GCM = []topology.CausalNode{start_node, exec_node}
	api.GCM = append(api.GCM, outcall_nodes...)
	api.GCM = append(api.GCM, end_node)

}

// callNodeName names one call of a state. A callee called more than once in
// the same visit gets B, B#2, ... Shared by the state graphs and by
// GenerateStateData, so the graph and the data name calls the same way.
func callNodeName(callee string, seen map[string]int) string {
	seen[callee]++
	if seen[callee] == 1 {
		return callee + "_call_latency"
	}
	return callee + "#" + strconv.Itoa(seen[callee]) + "_call_latency"
}

// generateStateCausalGraphs gives every PFA state its own causal graph: the
// state's calls -> __cost, and for start, the API's local exec and every
// state's cost -> the API's latency. leaf makes no calls and gets none.
func generateStateCausalGraphs(api *topology.API, outcalls map[string]*OutcallStats, serviceName string) {
	link := func(name, target string) topology.CausalNode {
		n := topology.CausalNode{Name: name, Service: serviceName}
		if target != "" {
			n.Links = []topology.LinkInfo{{Target: target}}
		}
		return n
	}
	latency := api.Name + "_latency"
	for i := range api.PFA {
		s := &api.PFA[i]
		switch s.ID {
		case "leaf":
		case "start":
			s.GCM = append(s.GCM, link(api.Name+"_local_exec", latency))
			for _, other := range api.PFA {
				if other.ID != "start" && other.ID != "leaf" {
					s.GCM = append(s.GCM, link(other.ID+"__cost", latency))
				}
			}
			s.GCM = append(s.GCM, link(latency, ""))
		default:
			// The id keeps repeated callees ("B||B"), unlike ChildrenOutcalls.
			// A repeat state "B#2" has the calls of "B".
			base, _, _ := strings.Cut(s.ID, "#")
			seen := map[string]int{}
			for _, oc := range strings.Split(base, "||") {
				s.GCM = append(s.GCM, link(callNodeName(outcalls[oc].APIName, seen), "__cost"))
			}
			s.GCM = append(s.GCM, link("__cost", ""))
		}
	}
}
