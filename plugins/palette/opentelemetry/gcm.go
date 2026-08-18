package opentelemetry

import "github.com/blueprint-uservices/palette/plugins/palette/topology"

func generateSimpleCausalGraph(api *topology.API, serviceName string) {
	start_node := topology.CausalNode{}
	start_node.Name = api.Name + "_called"
	start_node.Service = serviceName

	end_node := topology.CausalNode{}
	end_node.Name = api.Name + "_latency"
	end_node.Service = serviceName

	var outcall_nodes []topology.CausalNode
	for _, outcall := range api.Outcalls {
		prob_node := topology.CausalNode{}
		prob_node.Name = outcall.ID + "_called"
		prob_node.Service = serviceName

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

	api.GCM = []topology.CausalNode{start_node}
	api.GCM = append(api.GCM, outcall_nodes...)
	api.GCM = append(api.GCM, end_node)

}
