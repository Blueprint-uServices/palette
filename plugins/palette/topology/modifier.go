package topology

import (
	"errors"
	"fmt"
	"maps"
)

type Vertex struct {
	Id         string
	APIs       map[string]bool
	Edges      map[string]*Edge
	Properties map[string]float64
}

type Edge struct {
	Name         string
	SrcVertex    string
	DstVertex    string
	SrcOperation string
	DstOperation string
	Properties   map[string]float64
}

func newEdge(src string, src_op string, dst string, dst_op string) *Edge {
	edge := &Edge{SrcVertex: src, DstVertex: dst, SrcOperation: src_op,
		DstOperation: dst_op, Properties: make(map[string]float64)}
	edge.Name = GetEdgeName(src, src_op, dst, dst_op)

	return edge
}

func GetEdgeName(src string, src_op string, dst string, dst_op string) string {
	return src + "." + src_op + "-" + dst + "." + dst_op
}

type TopologyModifier struct {
	Graph map[string]map[string]bool
	Edges map[string]*Edge
	Services  map[string]*Vertex
	Ancestors map[string]map[string]bool
	t     *Topology
}

func NewTopologyModifier(topo *Topology) (*TopologyModifier, error) {
	tm := &TopologyModifier{t: topo, Graph: make(map[string]map[string]bool), Edges: make(map[string]*Edge),
		Services: make(map[string]*Vertex), Ancestors: make(map[string]map[string]bool)}
	err := tm.Init()
	if err != nil {
		return nil, err
	}

	return tm, nil
}

func (tm *TopologyModifier) Init() error {

	// Initialize the service map for tracking service definitions
	for _, s := range tm.t.Services {
		v := &Vertex{Id: s.Name, APIs: make(map[string]bool), Edges: make(map[string]*Edge), Properties: make(map[string]float64)}
		tm.Services[s.Name] = v
		// Initialize the service in the graph representation
		tm.Graph[s.Name] = make(map[string]bool)
	}

	// Initialize the dependency graph
	for _, s := range tm.t.Services {
		name := s.Name
		graph_vert := tm.Graph[name]
		vert_info := tm.Services[name]

		for _, api := range s.APIs {
			vert_info.APIs[api.Name] = true
			// Add API specific properties
			vert_info.Properties[api.Name+".exec"] = api.Exec
			vert_info.Properties[api.Name+".calls"] = float64(api.Calls)

			for _, oc := range api.Outcalls {
				if callee, ok := tm.Services[oc.ServiceName]; !ok {
					return errors.New(fmt.Sprintf("Service %s has a dependency on an unknown service %s", s.Name, oc.ServiceName))
				} else {
					if _, ok2 := graph_vert[oc.ServiceName]; !ok2 {
						graph_vert[oc.ServiceName] = true
					}
					// Add a new edge
					edge := newEdge(name, api.Name, oc.ServiceName, oc.APIName)
					tm.Edges[edge.Name] = edge

					// Add edges to vertex
					tm.AddEdge(edge.SrcVertex, edge.SrcOperation, edge.DstVertex, edge.DstOperation)
					tm.Services[edge.SrcVertex].Edges[edge.DstVertex] = edge

					// Ensure that the API is present in the callee
					callee.APIs[api.Name] = true
					tm.Services[oc.ServiceName] = callee

					// Update the ancestor graph
					var ance_vert map[string]bool
					if _, ok2 := tm.Ancestors[oc.ServiceName]; !ok2 {
						tm.Ancestors[oc.ServiceName] = make(map[string]bool)
					}
					ance_vert = tm.Ancestors[oc.ServiceName]

					if _, ok3 := ance_vert[name]; !ok3 {
						ance_vert[name] = true
					}
					tm.Ancestors[oc.ServiceName] = ance_vert
				}
			}
		}

		tm.Graph[name] = graph_vert
		tm.Services[name] = vert_info
	}

	return nil
}

func (tm *TopologyModifier) AddVertex(name string) error {

	if _, ok := tm.Graph[name]; ok {
		return errors.New(fmt.Sprintf("Service with name %s already exists", name))
	}
	tm.Graph[name] = make(map[string]bool)
	tm.Services[name] = &Vertex{Id: name, APIs: make(map[string]bool), Properties: make(map[string]float64)}

	return nil
}

func (tm *TopologyModifier) AddEdge(src string, src_op string, dst string, dst_op string) error {
	if _, ok := tm.Services[src]; !ok {
		return errors.New(fmt.Sprintf("Service with name %s does not exist", src))
	}
	if _, ok := tm.Services[dst]; !ok {
		return errors.New(fmt.Sprintf("Service with name %s does not exist", dst))
	}
	edgename := GetEdgeName(src, src_op, dst, dst_op)
	if _, ok := tm.Edges[edgename]; ok {
		return errors.New("Edge already exists in the topology")
	}
	edge := newEdge(src, src_op, dst, dst_op)
	edge.Properties["probability"] = float64(100)
	tm.Edges[edge.Name] = edge
	tm.Graph[src][dst] = true
	tm.Ancestors[dst][src] = true

	return nil
}

func (tm *TopologyModifier) Remove(name string, create_new_edges bool) error {
	if _, ok := tm.Graph[name]; !ok {
		return errors.New(fmt.Sprintf("Service with name %s does not exist", name))
	}
	v := tm.Services[name]

	// Remove vertex as ancestor from all of its children
	// for _, child := range v.Edges {
	// 	delete(tm.Ancestors[child.DstVertex], v.Id)
	// }

	var incoming_edges []*Edge

	// Ensure the ancestors and descendants get correctly connected (esp wrt to outcalls)
	all_ancestors := tm.Ancestors[name]
	// Get all incoming edges
	for ancestor, _ := range all_ancestors {
		ancestor_info := tm.Services[ancestor]
		to_be_deleted := []string{}
		for edge_name, e := range ancestor_info.Edges {
			// Incoming edge
			if e.DstVertex == name {
				incoming_edges = append(incoming_edges, e)
				to_be_deleted = append(to_be_deleted, edge_name)
			}
		}

		for _, edge_name := range to_be_deleted {
			// Remove the incoming edge from the ancestor
			delete(ancestor_info.Edges, edge_name)
			// Remove the edge from the global list of edges
			delete(tm.Edges, edge_name)
		}
		// Remove the vertex from the graph of the ancestor
		delete(tm.Graph[ancestor], name)
	}
	if create_new_edges {
		outgoing_edge_map := make(map[string][]*Edge)
		for _, e := range v.Edges {
			if _, ok := outgoing_edge_map[e.SrcOperation]; !ok {
				outgoing_edge_map[e.SrcOperation] = []*Edge{}
			}
			edge_list := outgoing_edge_map[e.SrcOperation]
			edge_list = append(edge_list, e)
			outgoing_edge_map[e.SrcOperation] = edge_list
		}

		for _, edge := range incoming_edges {
			if outgoing_edges, ok := outgoing_edge_map[edge.DstOperation]; ok {
				for _, outgoing_edge := range outgoing_edges {
					// Join the two edges
					new_edge_name := GetEdgeName(edge.SrcVertex, edge.SrcOperation, outgoing_edge.DstVertex, outgoing_edge.DstOperation)
					err := tm.AddEdge(edge.SrcVertex, edge.SrcOperation, outgoing_edge.DstVertex, outgoing_edge.DstOperation)
					if err != nil {
						return err
					}
					new_prob := edge.Properties["probability"] * outgoing_edge.Properties["probability"] / 100
					err = tm.SetEdgeProperty(new_edge_name, "probability", new_prob)
					if err != nil {
						return err
					}
				}
			}
		}
	}

	// Remove all the outgoing edges for the vertex
	for edge_name, _ := range v.Edges {
		delete(tm.Edges, edge_name)
	}
	// Delete all the data for the vertex
	delete(tm.Graph, name)
	delete(tm.Services, name)
	delete(tm.Ancestors, name)
	return nil
}

func (tm *TopologyModifier) SetVertexProperty(name string, key string, val float64) error {
	if v, ok := tm.Services[name]; !ok {
		return errors.New(fmt.Sprintf("No vertex/service exists with the name %s", name))
	} else {
		v.Properties[key] = val
		tm.Services[name] = v
	}
	return nil
}

func (tm *TopologyModifier) SetEdgeProperty(edge_name string, key string, val float64) error {
	if e, ok := tm.Edges[edge_name]; !ok {
		return errors.New(fmt.Sprintf("No edge exists with the name %s", edge_name))
	} else {
		e.Properties[key] = val
		tm.Edges[edge_name] = e
	}
	return nil
}

func (tm *TopologyModifier) Merge(name1 string, name2 string) {
	new_name := name1 + "_" + name2

	// Handles API name collisions
	tm.handleCollisions(name1, name2)

	// Create a list of local edges
	local, local_map := tm.newLocalEdges(name1, name2, new_name)

	// Create list of inbound edges from ancestors to new vertex
	inbound1 := tm.newInboundEdges(name1, new_name, local_map)
	inbound2 := tm.newInboundEdges(name2, new_name, local_map)
	inbound := append(inbound1, inbound2...)

	// Create list of outbound edges from new vertex to children
	outbound1 := tm.newOutboundEdges(name1, new_name, local_map)
	outbound2 := tm.newOutboundEdges(name2, new_name, local_map)
	outbound := append(outbound1, outbound2...)

	// Create new vertex
	vertex1 := tm.Services[name1]
	vertex2 := tm.Services[name2]
	new_vertex := Vertex{Id: new_name, APIs: make(map[string]bool),
		Edges: make(map[string]*Edge), Properties: make(map[string]float64)}
	maps.Copy(new_vertex.APIs, vertex1.APIs)
	maps.Copy(new_vertex.APIs, vertex2.APIs)
	maps.Copy(new_vertex.Properties, vertex1.Properties)
	maps.Copy(new_vertex.Properties, vertex2.Properties)
	// TODO: Turn this edge slice into a map so we can call Copy
	for _, edge := range local {
		new_vertex.Edges[edge.Name] = edge
	}
	for _, edge := range outbound {
		new_vertex.Edges[edge.Name] = edge
	}

	// Remove old edges from topology
	tm.removeEdgesFromTopo(vertex1.Edges)
	tm.removeEdgesFromTopo(vertex2.Edges)

	// Remove old vertices from topology
	tm.removeVertexFromTopo(vertex1)
	tm.removeVertexFromTopo(vertex2)

	// Update ancestors in topology
	tm.updateAncestorsInTopo(vertex1, &new_vertex, name1, name2)
	tm.updateAncestorsInTopo(vertex2, &new_vertex, name1, name2)

	// Add edges to topology
	tm.addEdgesToTopo(local)
	tm.addEdgesToTopo(inbound)
	tm.addEdgesToTopo(outbound)

	// Add ancestors to topology
	tm.addAncestorsToTopo(&new_vertex, inbound)

	// Add merged vertex to topology
	tm.addVertexToTopo(&new_vertex, vertex1, vertex2)

	// // Add new dependencies to graph
	// tm.addAllDependencies(&new_vertex, vertex1, vertex2)

	// // Remove old dependencies
	// tm.removeDependencies(vertex1)
	// tm.removeDependencies(vertex2)
}

// func (tm *TopologyModifier) Merge(name1 string, name2 string) (*Vertex, error) {
// 	// Create a new vertex
// 	new_name := name1 + "_" + name2
// 	err := tm.AddVertex(new_name)
// 	if err != nil {
// 		return nil, err
// 	}

// 	v := tm.Services[new_name]
// 	old_v1 := tm.Services[name1]
// 	old_v2 := tm.Services[name2]

// 	// Merge the API & property maps
// 	maps.Copy(v.APIs, old_v1.APIs)
// 	maps.Copy(v.APIs, old_v2.APIs)
// 	maps.Copy(v.Properties, old_v1.Properties)
// 	maps.Copy(v.Properties, old_v2.Properties)

// 	// Handle the collisions
// 	// 1. Find all collisions
// 	collisions := make(map[string]bool)
// 	for api, _ := range old_v1.APIs {
// 		if _, ok := old_v2.APIs[api]; ok {
// 			collisions[api] = true
// 		}
// 	}
// 	// 2. Handle collisions
// 	for collision, _ := range collisions {
// 		delete(v.APIs, collision)
// 		v.APIs[collision+"_1"] = true
// 		v.APIs[collision+"_2"] = true
// 		to_be_deleted := []string{}
// 		new_props := make(map[string]float64)
// 		for prop, _ := range v.Properties {
// 			pieces := strings.Split(prop, ".")
// 			if pieces[0] == collision {
// 				to_be_deleted = append(to_be_deleted, prop)
// 				new_props[pieces[0]+"_1."+pieces[1]] = old_v1.Properties[collision+"."+pieces[1]]
// 				new_props[pieces[0]+"_2."+pieces[1]] = old_v2.Properties[collision+"."+pieces[1]]
// 			}
// 		}
// 		for _, prop_name := range to_be_deleted {
// 			delete(v.Properties, prop_name)
// 		}
// 		maps.Copy(v.Properties, new_props)
// 	}

// 	// Create new edges

// 	// Fix outgoing edges
// 	fix_outgoing_edges := func(edges map[string]*Edge, suffix string) error {
// 		for _, edge := range edges {
// 			src := edge.SrcOperation
// 			if _, ok := collisions[edge.SrcOperation]; ok {
// 				src = src + suffix
// 			}
// 			err := tm.AddEdge(new_name, src, edge.DstVertex, edge.DstOperation)
// 			if err != nil {
// 				return err
// 			}
// 			new_edge_name := GetEdgeName(new_name, src, edge.DstVertex, edge.DstOperation)
// 			edge := tm.edges[new_edge_name]
// 			old_edge := tm.edges[edge.Name]
// 			maps.Copy(edge.Properties, old_edge.Properties)

// 		}
// 		return nil
// 	}
// 	err = fix_outgoing_edges(old_v1.Edges, "_1")
// 	if err != nil {
// 		return nil, err
// 	}
// 	err = fix_outgoing_edges(old_v2.Edges, "_2")
// 	if err != nil {
// 		return nil, err
// 	}

// 	// Fix incoming edges
// 	fix_incoming_edges := func(vertex_name string, suffix string) error {
// 		all_ancestors := tm.Ancestors[vertex_name]
// 		fmt.Println("vertex_name=" + vertex_name)
// 		fmt.Println(all_ancestors)
// 		var incoming_edges []*Edge
// 		for ancestor, _ := range all_ancestors {
// 			ancestor_info := tm.Services[ancestor]
// 			for _, edge := range ancestor_info.Edges {
// 				if edge.DstVertex == vertex_name {
// 					incoming_edges = append(incoming_edges, edge)
// 				}
// 			}
// 		}
// 		fmt.Println(incoming_edges)
// 		fmt.Println()
// 		for _, e := range incoming_edges {
// 			dst := e.DstOperation
// 			if _, ok := collisions[e.DstOperation]; ok {
// 				dst = dst + suffix
// 			}
// 			err := tm.AddEdge(e.SrcVertex, e.SrcOperation, new_name, dst)
// 			if err != nil {
// 				return err
// 			}
// 			new_edge_name := GetEdgeName(e.SrcVertex, e.SrcOperation, new_name, dst)
// 			edge := tm.edges[new_edge_name]
// 			maps.Copy(edge.Properties, e.Properties)
// 		}

// 		return nil
// 	}
// 	err = fix_incoming_edges(old_v1.Id, "_1")
// 	if err != nil {
// 		return nil, err
// 	}

// 	err = fix_incoming_edges(old_v2.Id, "_2")
// 	if err != nil {
// 		return nil, err
// 	}
// 	// Remove all the old vertices
// 	tm.Remove(name1, false) // Don't create new connections between ancestors and descendants of the node
// 	tm.Remove(name2, false) // Don't create new connections between ancestors and descendants of the node
// 	return v, nil
// }

func (tm *TopologyModifier) RegenerateUpdatedTopology() (*Topology, error) {
	// TODO: Implement this
	return tm.t, nil
}

func (tm *TopologyModifier) handleCollisions(name1 string, name2 string) {

}

func (tm *TopologyModifier) newLocalEdges(old_vertex_name1 string, old_vertex_name2 string, 
		new_vertex_name string) ([]*Edge, map[string]bool) {
	local := []*Edge{}
	local_map := make(map[string]bool)

	for _, edge := range tm.Services[old_vertex_name1].Edges {
		if edge.DstVertex == old_vertex_name2 {
			new_local_edge := newEdge(new_vertex_name, edge.SrcOperation, new_vertex_name, edge.DstOperation)
			local = append(local, new_local_edge)
			local_map[old_vertex_name1] = true
			local_map[old_vertex_name2] = true
		}
	}

	for _, edge := range tm.Services[old_vertex_name2].Edges {
		if edge.DstVertex == old_vertex_name1 {
			new_local_edge := newEdge(new_vertex_name, edge.SrcOperation, new_vertex_name, edge.DstOperation)
			local = append(local, new_local_edge)
			local_map[old_vertex_name1] = true
			local_map[old_vertex_name2] = true
		}
	}

	return local, local_map
}

func (tm *TopologyModifier) newInboundEdges(old_vertex_name string, new_vertex_name string, 
		local_map map[string]bool) []*Edge {
	inbound := []*Edge{}

	for ancestor_name := range tm.Ancestors[old_vertex_name] {
		for _, ancestor_edge := range tm.Services[ancestor_name].Edges {
			_, is_local := local_map[old_vertex_name]
			if ancestor_edge.DstVertex == old_vertex_name && !is_local {
				new_inbound_edge := newEdge(ancestor_edge.SrcVertex, ancestor_edge.SrcOperation,
					new_vertex_name, ancestor_edge.DstOperation)
				inbound = append(inbound, new_inbound_edge)
			}
		}
	}

	return inbound
}

func (tm *TopologyModifier) newOutboundEdges(old_vertex_name string, new_vertex_name string,
		local_map map[string]bool) []*Edge {
	outbound := []*Edge{}

	for _, edge := range tm.Services[old_vertex_name].Edges {
		_, is_local := local_map[old_vertex_name]
		if !is_local {
			new_outbound_edge := newEdge(new_vertex_name, edge.SrcOperation, edge.DstVertex, edge.DstOperation)
			outbound = append(outbound, new_outbound_edge)
		}
	}

	return outbound
}

func (tm *TopologyModifier) addVertexToTopo(new_vertex *Vertex, old_vertex1 *Vertex, old_vertex2 *Vertex) {
	tm.Services[new_vertex.Id] = new_vertex
	tm.addAllDependencies(new_vertex, old_vertex1, old_vertex2)
}

func (tm *TopologyModifier) removeVertexFromTopo(vertex *Vertex) {
	delete(tm.Services, vertex.Id)
	delete(tm.Graph, vertex.Id)
}

func (tm *TopologyModifier) addEdgesToTopo(edges []*Edge) {
	for _, edge := range edges {
		tm.addEdgeToTopo(edge)
	}
}

func (tm *TopologyModifier) addEdgeToTopo(edge *Edge) {
	tm.Edges[edge.Name] = edge
}

func (tm *TopologyModifier) removeEdgesFromTopo(edges map[string]*Edge) {
	for _, edge := range edges {
		tm.removeEdgeFromTopo(edge)
	}
}

func (tm *TopologyModifier) removeEdgeFromTopo(edge *Edge) {
	// Remove edge from topology modifier
	delete(tm.Edges, edge.Name)
}

func (tm *TopologyModifier) updateAncestorsInTopo(old_vertex *Vertex, merged_vertex *Vertex,
		old_name1 string, old_name2 string) {
	for ancestor_name := range tm.Ancestors[old_vertex.Id] {
		ancestor, ok := tm.Services[ancestor_name]
		if ok {
			tm.updateAncestorEdge(merged_vertex, ancestor, old_name1, old_name2)
		}
	}

	delete(tm.Ancestors, old_vertex.Id)
}

func (tm *TopologyModifier) updateAncestorEdge(merged_vertex *Vertex, ancestor *Vertex, 
		old_name1 string, old_name2 string) {
	new_edges := []string{}
	for _, edge := range ancestor.Edges {
		if (edge.DstVertex == old_name1 || edge.DstVertex == old_name2) {
			delete(ancestor.Edges, edge.Name)
			delete(tm.Edges, edge.Name)
			delete(tm.Graph[ancestor.Id], edge.DstVertex)
			updated_edge_name := GetEdgeName(ancestor.Id, edge.SrcOperation, merged_vertex.Id, edge.DstOperation)
			new_edges = append(new_edges, updated_edge_name)
		}
	}

	for _, new_edge_name := range new_edges {
		updated_edge := merged_vertex.Edges[merged_vertex.Id]
		ancestor.Edges[new_edge_name] = updated_edge
		tm.Edges[new_edge_name] = updated_edge
		_, ok := tm.Ancestors[merged_vertex.Id]
		if !ok {
			tm.Ancestors[merged_vertex.Id] = make(map[string]bool)
		} 
		tm.Ancestors[merged_vertex.Id][ancestor.Id] = true
		
		_, ok = tm.Graph[ancestor.Id]
		if !ok {
			tm.Graph[ancestor.Id] = make(map[string]bool)
		}
		tm.Graph[ancestor.Id][merged_vertex.Id] = true
	}
}

func (tm *TopologyModifier) addAncestorsToTopo(vertex *Vertex, inbound []*Edge) {
	for _, edge := range inbound {
		tm.addAncestorToTopo(vertex, edge.SrcOperation)
	}
}

func (tm *TopologyModifier) addAncestorToTopo(vertex *Vertex, ancestor_name string) {
	tm.Ancestors[vertex.Id][ancestor_name] = true
}

// func (tm *TopologyModifier) removeDependencies(vertex *Vertex) {
// 	delete(tm.Graph, vertex.Id)
// }

func (tm *TopologyModifier) addAllDependencies(new_vertex *Vertex, 
		old_vertex1 *Vertex,  old_vertex2 *Vertex) {
	
	tm.addDependenciesVertex(old_vertex1, new_vertex)
	tm.addDependenciesVertex(old_vertex2, new_vertex)
}

func (tm *TopologyModifier) addDependenciesVertex(old_vertex *Vertex, new_vertex *Vertex) {
	for dependency, _ := range tm.Graph[old_vertex.Id] {
		_, ok := tm.Graph[new_vertex.Id]
		if !ok {
			tm.Graph[new_vertex.Id] = make(map[string]bool)
		}
		tm.Graph[new_vertex.Id][dependency] = true
	}
}