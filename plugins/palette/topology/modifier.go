package topology

import (
	"errors"
	"fmt"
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
	tm := &TopologyModifier{t: topo, graph: make(map[string]map[string]bool), services: make(map[string]*Vertex), ancestors: make(map[string]map[string]bool)}
	err := tm.Init()
	if err != nil {
		return nil, err
	}

	return tm, nil
}

func (tm *TopologyModifier) Init() error {

	// Initialize the service map for tracking service definitions
	for _, s := range tm.t.Services {
		v := &Vertex{Id: s.Name, Edges: make(map[string]*Edge), Properties: make(map[string]float64)}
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
					ance_vert := tm.ancestors[oc.ServiceName]
					if _, ok2 := ance_vert[name]; !ok2 {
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

	return nil
}

func (tm *TopologyModifier) Remove(name string) error {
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
	tm.AddVertex(new_name)

	// Merge the APIs & find all collisions

	// Merge the property maps

	// Create new edges

	// Remove all the old vertices
	tm.Remove(name1)
	tm.Remove(name2)
	return nil
}

func (tm *TopologyModifier) RegenerateUpdatedTopology() (*Topology, error) {
	// TODO: Implement this
	return tm.t, nil
}
