package topology

import (
	"fmt"
	"maps"
	"sort"
)

type Edge struct {
	Id             string
	SrcVertex      *Vertex
	DstVertex      *Vertex
	InjectOverhead bool

	Properties map[string]float64
}

type Vertex struct {
	Id         string
	Name       string
	Partition  string
	Origin     string
	Outgoing   map[string]*Edge
	Incoming   map[string]*Edge
	Properties map[string]float64
	PFA        []State
	GCM        []CausalNode
}

type Partition struct {
	Id       string
	FullId   string
	Vertices map[string]*Vertex
}

type TopologyModifier struct {
	Partitions map[string]*Partition
	Vertices   map[string]*Vertex
	Edges      map[string]*Edge
	t          *Topology
}

func NewTopologyModifier(topo *Topology) (*TopologyModifier, error) {
	tm := &TopologyModifier{Partitions: make(map[string]*Partition),
		Vertices: make(map[string]*Vertex),
		Edges:    make(map[string]*Edge),
		t:        topo}

	err := tm.Init()
	if err != nil {
		return nil, err
	}

	return tm, nil
}

func GetEdgeId(src_vertex string, dst_vertex string) string {
	return src_vertex + "-" + dst_vertex
}

func (tm *TopologyModifier) PrintGraph() {
	for _, partition := range tm.Partitions {
		fmt.Println("\033[32mPartition: " + partition.Id + "\033[0m")

		for _, vertex := range partition.Vertices {
			fmt.Println("  \033[34mVertex: " + vertex.Id + "\033[0m")
			fmt.Println("    Properties: ")
			for key, property := range vertex.Properties {
				fmt.Printf("      %s:%f\n", key, property)
			}
			fmt.Println("    Outgoing: ")
			for _, edge := range vertex.Outgoing {
				fmt.Printf("      \033[35m%s->%s\033[0m\n", edge.SrcVertex.Id, edge.DstVertex.Id)
				for key, property := range edge.Properties {
					fmt.Printf("        %s:%f\n", key, property)
				}
			}
			fmt.Println("    Incoming: ")
			for _, edge := range vertex.Incoming {
				fmt.Printf("      \033[35m%s->%s\033[0m\n", edge.SrcVertex.Id, edge.DstVertex.Id)
				for key, property := range edge.Properties {
					fmt.Printf("        %s:%f\n", key, property)
				}
			}
		}
	}
}

func (tm *TopologyModifier) Init() error {
	// Create partitions
	for _, service := range tm.t.Services {
		fullName := service.FullName
		if fullName == "" {
			fullName = service.Name
		}
		partition := Partition{Id: service.Name, FullId: fullName, Vertices: make(map[string]*Vertex)}
		// Create vertices
		for _, api := range service.APIs {
			origin := api.Origin
			if origin == "" {
				origin = service.Name
			}
			vertex := Vertex{Id: api.ID,
				Name:       api.Name,
				Partition:  service.Name,
				Origin:     origin,
				Outgoing:   make(map[string]*Edge),
				Incoming:   make(map[string]*Edge),
				Properties: make(map[string]float64),
				PFA:        api.PFA,
				GCM:        api.GCM}
			vertex.Properties["calls"] = float64(api.Calls)
			vertex.Properties["exec"] = api.Exec
			partition.Vertices[vertex.Id] = &vertex
			tm.Vertices[vertex.Id] = &vertex
		}
		tm.Partitions[partition.Id] = &partition
	}

	// Create edges
	for _, service := range tm.t.Services {
		for _, api := range service.APIs {
			for _, outcall := range api.Outcalls {
				edge_id := GetEdgeId(api.ID, outcall.ID)
				properties := make(map[string]float64)
				properties["probability"] = float64(outcall.Probability)

				src_vertex := tm.Partitions[service.Name].Vertices[api.ID]
				dst_vertex := tm.Partitions[outcall.ServiceName].Vertices[outcall.ID]

				edge := Edge{Id: edge_id,
					SrcVertex:      src_vertex,
					DstVertex:      dst_vertex,
					InjectOverhead: outcall.InjectOverhead,
					Properties:     properties}

				// Add outgoing edge to src
				src_vertex.Outgoing[edge.Id] = &edge

				// Add incoming edge to dst
				dst_vertex.Incoming[edge.Id] = &edge

				tm.Edges[edge_id] = &edge
			}
		}
	}

	return nil
}

func (tm *TopologyModifier) RemoveEdge(src_partition_id string, src_vertex_id string,
	dst_partition string, dst_vertex string) {
	edge_id := GetEdgeId(src_vertex_id, dst_vertex)

	// Remove edge in caller
	delete(tm.Vertices[src_vertex_id].Outgoing, edge_id)
	// Remove edge in callee
	delete(tm.Vertices[dst_vertex].Incoming, edge_id)

	// Remove edge in topology
	delete(tm.Edges, edge_id)
}

func (tm *TopologyModifier) RemoveVertex(partition_id string, vertex_id string, connect bool) {
	vertex := tm.Vertices[vertex_id]
	old_incoming := map[string]*Edge{}
	old_outgoing := map[string]*Edge{}
	maps.Copy(old_incoming, vertex.Incoming)
	maps.Copy(old_outgoing, vertex.Outgoing)

	// Remove all outgoing
	for _, edge := range tm.Vertices[vertex_id].Outgoing {
		tm.RemoveEdge(edge.SrcVertex.Partition, edge.SrcVertex.Id,
			edge.DstVertex.Partition, edge.DstVertex.Id)

		// The destination vertex is now a dangling so remove it
		dst_vertex := tm.Vertices[edge.DstVertex.Id]
		n_incoming := len(dst_vertex.Incoming)
		if !connect && n_incoming == 0 {
			tm.RemoveVertex(dst_vertex.Partition, dst_vertex.Id, false)

			// If there are no more vertices in this partition remove partition
			if len(tm.Partitions[dst_vertex.Partition].Vertices) == 0 {
				delete(tm.Partitions, dst_vertex.Partition)
			}
		}
	}

	// Remove all incoming
	for _, edge := range tm.Vertices[vertex_id].Incoming {
		tm.RemoveEdge(edge.SrcVertex.Partition, edge.SrcVertex.Id,
			edge.DstVertex.Partition, edge.DstVertex.Id)
	}

	// Connect parents of this vertex to its children uf connect flag passed
	if connect {
		tm.connectParentsChildren(old_incoming, old_outgoing)
	}

	// Remove this vertex
	delete(tm.Partitions[partition_id].Vertices, vertex_id)
	delete(tm.Vertices, vertex_id)
}

func (tm *TopologyModifier) RemovePartition(partition_id string, connect bool) {
	for _, vertex := range tm.Partitions[partition_id].Vertices {
		tm.RemoveVertex(vertex.Partition, vertex.Id, connect)
	}

	delete(tm.Partitions, partition_id)
}

func (tm *TopologyModifier) MergePartitions(
	partition1_name string,
	partition1_full_name string,
	partition2_name string,
	partition2_full_name string,
) {
	new_partition_full_name := partition1_full_name + "-" + partition2_full_name
	new_partition_name := partition1_name

	// Create vertex map
	vertices := map[string]*Vertex{}
	for _, vertex := range tm.Partitions[partition1_name].Vertices {
		vertices[vertex.Id] = vertex
	}

	for _, vertex := range tm.Partitions[partition2_name].Vertices {
		vertices[vertex.Id] = vertex
	}

	// An edge running between the two partitions stops being a remote call and
	// becomes a local call, so it is marked for the remote call overhead to be injected back
	for _, vertex := range vertices {
		for _, edge := range vertex.Outgoing {
			if _, ok := vertices[edge.DstVertex.Id]; !ok {
				continue
			}
			if edge.SrcVertex.Partition != edge.DstVertex.Partition {
				edge.InjectOverhead = true
			}
		}
	}

	for _, vertex := range vertices {
		vertex.Partition = new_partition_name
	}

	new_partition := Partition{Id: new_partition_name, FullId: new_partition_full_name, Vertices: vertices}

	delete(tm.Partitions, partition1_name)
	delete(tm.Partitions, partition2_name)

	tm.Partitions[new_partition.Id] = &new_partition
}

func (tm *TopologyModifier) connectParentsChildren(incoming map[string]*Edge,
	outgoing map[string]*Edge) {
	fmt.Println(incoming)
	fmt.Println(outgoing)
	for _, in_edge := range incoming {
		parent := in_edge.SrcVertex
		for _, out_edge := range outgoing {
			child := out_edge.DstVertex
			// Create a new edge
			new_edge_id := GetEdgeId(parent.Id, child.Id)
			new_edge := Edge{Id: new_edge_id,
				SrcVertex:  parent,
				DstVertex:  child,
				Properties: make(map[string]float64)}

			// Calculate new probability
			new_prob := in_edge.Properties["probability"] * out_edge.Properties["probability"]
			new_edge.Properties["probability"] = new_prob

			// Update edge maps
			parent.Outgoing[new_edge_id] = &new_edge
			child.Incoming[new_edge_id] = &new_edge
			tm.Edges[new_edge_id] = &new_edge
		}
	}
}

func (tm *TopologyModifier) RegenerateUpdatedTopology() (*Topology, error) {
	partition_ids := make([]string, 0, len(tm.Partitions))
	for id := range tm.Partitions {
		partition_ids = append(partition_ids, id)
	}
	sort.Strings(partition_ids)

	var topo Topology
	for _, partition_id := range partition_ids {
		partition := tm.Partitions[partition_id]

		vertex_ids := make([]string, 0, len(partition.Vertices))
		for id := range partition.Vertices {
			vertex_ids = append(vertex_ids, id)
		}
		sort.Strings(vertex_ids)

		service := Service{Name: partition.Id, FullName: partition.FullId}
		for _, vertex_id := range vertex_ids {
			vertex := partition.Vertices[vertex_id]

			api := API{
				Name:   vertex.Name,
				ID:     vertex.Id,
				Origin: vertex.Origin,
				Calls:  int(vertex.Properties["calls"]),
				Exec:   vertex.Properties["exec"],
				PFA:    vertex.PFA,
			}

			edge_ids := make([]string, 0, len(vertex.Outgoing))
			for id := range vertex.Outgoing {
				edge_ids = append(edge_ids, id)
			}
			sort.Strings(edge_ids)
			for _, edge_id := range edge_ids {
				edge := vertex.Outgoing[edge_id]
				outcall := Outcall{
					Probability:    int(edge.Properties["probability"]),
					ServiceName:    edge.DstVertex.Partition,
					APIName:        edge.DstVertex.Name,
					ID:             edge.DstVertex.Id,
					InjectOverhead: edge.InjectOverhead,
				}
				if edge.InjectOverhead {
					outcall.Origin = edge.DstVertex.Origin
				}
				api.Outcalls = append(api.Outcalls, outcall)
			}

			for _, node := range vertex.GCM {
				new_node := node
				new_node.Service = vertex.Partition
				api.GCM = append(api.GCM, new_node)
			}

			service.APIs = append(service.APIs, api)
		}

		topo.Services = append(topo.Services, service)
	}

	return &topo, nil
}
