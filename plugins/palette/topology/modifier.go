package topology

import (
	"errors"
	"fmt"
	"maps"
	"strings"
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
	edge := &Edge{SrcVertex: src, DstVertex: dst, SrcOperation: src_op, DstOperation: dst_op}
	edge.Name = GetEdgeName(src, src_op, dst, dst_op)

	return edge
}

func GetEdgeName(src string, src_op string, dst string, dst_op string) string {
	return src + "." + src_op + "-" + dst + ".dst_op"
}

type TopologyModifier struct {
	t         *Topology
	graph     map[string]map[string]bool
	services  map[string]*Vertex
	edges     map[string]*Edge
	ancestors map[string]map[string]bool
}

func NewTopologyModifier(topo *Topology) (*TopologyModifier, error) {

	tm := &TopologyModifier{t: topo, graph: make(map[string]map[string]bool), edges: make(map[string]*Edge), 
			services: make(map[string]*Vertex), ancestors: make(map[string]map[string]bool)}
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
		tm.services[s.Name] = v
		// Initialize the service in the graph representation
		tm.graph[s.Name] = make(map[string]bool)
	}

	// Initialize the graph dependency graph
	for _, s := range tm.t.Services {
		name := s.Name
		graph_vert := tm.graph[name]
		vert_info := tm.services[name]

		for _, api := range s.APIs {
			vert_info.APIs[api.Name] = true
			// Add API specific properties
			vert_info.Properties[api.Name+".exec"] = api.Exec
			vert_info.Properties[api.Name+".calls"] = float64(api.Calls)

			for _, oc := range api.Outcalls {
				if callee, ok := tm.services[oc.ServiceName]; !ok {
					return errors.New(fmt.Sprintf("Service %s has a dependency on an unknown service %s", s.Name, oc.ServiceName))
				} else {
					if _, ok2 := graph_vert[oc.ServiceName]; !ok2 {
						graph_vert[oc.ServiceName] = true
					}
					// Add a new edge
					edge := newEdge(name, api.Name, oc.ServiceName, oc.APIName)
					tm.edges[edge.Name] = edge

					// Ensure that the API is present in the callee
					callee.APIs[api.Name] = true
					tm.services[oc.ServiceName] = callee

					// Update the ancestor graph
					var ance_vert map[string]bool
					if _, ok2 := tm.ancestors[oc.ServiceName]; !ok2 {
						tm.ancestors[oc.ServiceName] = make(map[string]bool)
					}
					ance_vert = tm.ancestors[oc.ServiceName]

					if _, ok3 := ance_vert[name]; !ok3 {
						ance_vert[name] = true
					}
					tm.ancestors[oc.ServiceName] = ance_vert
				}
			}
		}

		tm.graph[name] = graph_vert
		tm.services[name] = vert_info
	}

	return nil
}

func (tm *TopologyModifier) AddVertex(name string) error {

	if _, ok := tm.graph[name]; ok {
		return errors.New(fmt.Sprintf("Service with name %s already exists", name))
	}
	tm.graph[name] = make(map[string]bool)
	tm.services[name] = &Vertex{Id: name, APIs: make(map[string]bool), Properties: make(map[string]float64)}

	return nil
}

func (tm *TopologyModifier) AddEdge(src string, src_op string, dst string, dst_op string) error {
	if _, ok := tm.services[src]; !ok {
		return errors.New(fmt.Sprintf("Service with name %s does not exist", src))
	}
	if _, ok := tm.services[dst]; !ok {
		return errors.New(fmt.Sprintf("Service with name %s does not exist", dst))
	}
	edgename := GetEdgeName(src, src_op, dst, dst_op)
	if _, ok := tm.edges[edgename]; ok {
		return errors.New("Edge already exists in the topology")
	}
	edge := newEdge(src, src_op, dst, dst_op)
	edge.Properties["probability"] = float64(100)
	tm.edges[edge.Name] = edge
	tm.graph[src][dst] = true
	tm.ancestors[dst][src] = true

	return nil
}

func (tm *TopologyModifier) Remove(name string, create_new_edges bool) error {
	if _, ok := tm.graph[name]; !ok {
		return errors.New(fmt.Sprintf("Service with name %s does not exist", name))
	}
	v := tm.services[name]

	var incoming_edges []*Edge

	// Ensure the ancestors and descendants get correctly connected (esp wrt to outcalls)
	all_ancestors := tm.ancestors[name]
	// Get all incoming edges
	for ancestor, _ := range all_ancestors {
		ancestor_info := tm.services[ancestor]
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
			delete(tm.edges, edge_name)
		}
		// Remove the vertex from the graph of the ancestor
		delete(tm.graph[ancestor], name)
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
		delete(tm.edges, edge_name)
	}
	// Delete all the data for the vertex
	delete(tm.graph, name)
	delete(tm.services, name)
	delete(tm.ancestors, name)
	return nil
}

func (tm *TopologyModifier) SetVertexProperty(name string, key string, val float64) error {
	if v, ok := tm.services[name]; !ok {
		return errors.New(fmt.Sprintf("No vertex/service exists with the name %s", name))
	} else {
		v.Properties[key] = val
		tm.services[name] = v
	}
	return nil
}

func (tm *TopologyModifier) SetEdgeProperty(edge_name string, key string, val float64) error {
	if e, ok := tm.edges[edge_name]; !ok {
		return errors.New(fmt.Sprintf("No edge exists with the name %s", edge_name))
	} else {
		e.Properties[key] = val
		tm.edges[edge_name] = e
	}
	return nil
}

func (tm *TopologyModifier) Merge(name1 string, name2 string) error {
	// Create a new vertex
	new_name := name1 + "_" + name2
	err := tm.AddVertex(new_name)
	if err != nil {
		return err
	}

	v := tm.services[new_name]
	old_v1 := tm.services[name1]
	old_v2 := tm.services[name2]

	// Merge the API & property maps
	maps.Copy(v.APIs, old_v1.APIs)
	maps.Copy(v.APIs, old_v2.APIs)
	maps.Copy(v.Properties, old_v1.Properties)
	maps.Copy(v.Properties, old_v2.Properties)

	// Handle the collisions
	// 1. Find all collisions
	collisions := make(map[string]bool)
	for api, _ := range old_v1.APIs {
		if _, ok := old_v2.APIs[api]; ok {
			collisions[api] = true
		}
	}
	// 2. Handle collisions
	for collision, _ := range collisions {
		delete(v.APIs, collision)
		v.APIs[collision+"_1"] = true
		v.APIs[collision+"_2"] = true
		to_be_deleted := []string{}
		new_props := make(map[string]float64)
		for prop, _ := range v.Properties {
			pieces := strings.Split(prop, ".")
			if pieces[0] == collision {
				to_be_deleted = append(to_be_deleted, prop)
				new_props[pieces[0]+"_1."+pieces[1]] = old_v1.Properties[collision+"."+pieces[1]]
				new_props[pieces[0]+"_2."+pieces[1]] = old_v2.Properties[collision+"."+pieces[1]]
			}
		}
		for _, prop_name := range to_be_deleted {
			delete(v.Properties, prop_name)
		}
		maps.Copy(v.Properties, new_props)
	}

	// Create new edges

	// Fix outgoing edges
	fix_outgoing_edges := func(edges map[string]*Edge, suffix string) error {
		for _, edge := range edges {
			src := edge.SrcOperation
			if _, ok := collisions[edge.SrcOperation]; ok {
				src = src + suffix
			}
			err := tm.AddEdge(new_name, src, edge.DstVertex, edge.DstOperation)
			if err != nil {
				return err
			}
			new_edge_name := GetEdgeName(new_name, src, edge.DstVertex, edge.DstOperation)
			edge := tm.edges[new_edge_name]
			old_edge := tm.edges[edge.Name]
			maps.Copy(edge.Properties, old_edge.Properties)

		}
		return nil
	}
	err = fix_outgoing_edges(old_v1.Edges, "_1")
	if err != nil {
		return err
	}
	err = fix_outgoing_edges(old_v2.Edges, "_2")
	if err != nil {
		return err
	}

	// Fix incoming edges
	fix_incoming_edges := func(vertex_name string, suffix string) error {
		all_ancestors := tm.ancestors[vertex_name]
		var incoming_edges []*Edge
		for ancestor, _ := range all_ancestors {
			ancestor_info := tm.services[ancestor]
			for _, edge := range ancestor_info.Edges {
				if edge.DstVertex == vertex_name {
					incoming_edges = append(incoming_edges, edge)
				}
			}
		}
		for _, e := range incoming_edges {
			dst := e.DstOperation
			if _, ok := collisions[e.DstOperation]; ok {
				dst = dst + suffix
			}
			err := tm.AddEdge(e.SrcVertex, e.SrcOperation, new_name, dst)
			if err != nil {
				return err
			}
			new_edge_name := GetEdgeName(e.SrcVertex, e.SrcOperation, new_name, dst)
			edge := tm.edges[new_edge_name]
			maps.Copy(edge.Properties, e.Properties)
		}

		return nil
	}
	err = fix_incoming_edges(old_v1.Id, "_1")
	if err != nil {
		return err
	}

	err = fix_incoming_edges(old_v2.Id, "_2")
	if err != nil {
		return err
	}
	// Remove all the old vertices
	tm.Remove(name1, false) // Don't create new connections between ancestors and descendants of the node
	tm.Remove(name2, false) // Don't create new connections between ancestors and descendants of the node
	return nil
}

func (tm *TopologyModifier) RegenerateUpdatedTopology() (*Topology, error) {
	// TODO: Implement this
	return tm.t, nil
}
