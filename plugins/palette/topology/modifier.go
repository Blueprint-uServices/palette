package topology

import (
	"fmt"
)

type Edge struct {
	Id         string
	SrcVertex  *Vertex
	DstVertex  *Vertex
	Properties map[string]float64
}

type Vertex struct {
	Id         string
	Partition  string
	Outgoing   map[string]*Edge
	Incoming   map[string]*Edge
	Properties map[string]float64
}

type Partition struct {
	Id       string
	Vertices map[string]*Vertex
}

type TopologyModifier struct {
	Partitions map[string]*Partition
	Vertices map[string]*Vertex
	Edges map[string]*Edge
	t          *Topology
}

func NewTopologyModifier(topo *Topology) (*TopologyModifier, error) {
	tm := &TopologyModifier{Partitions: make(map[string]*Partition), 
		Vertices: make(map[string]*Vertex),
		Edges: make(map[string]*Edge),
		t: topo}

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
		fmt.Println("Partition: " + partition.Id)

		for _, vertex := range partition.Vertices {
			fmt.Println("  Vertex: " + vertex.Id)
			fmt.Println("    Outgoing: ")
			for _, edge := range vertex.Outgoing {
				fmt.Printf("      %s->%s\n", edge.SrcVertex.Id, edge.DstVertex.Id)
			}
			fmt.Println("    Incoming: ")
			for _, edge := range vertex.Incoming {
				fmt.Printf("      %s->%s\n", edge.SrcVertex.Id, edge.DstVertex.Id)
			}
		}
		fmt.Println()
	}
}

func (tm *TopologyModifier) Init() error {
	// Create partitions
	for _, service := range tm.t.Services {
		partition := Partition{Id: service.Name, Vertices: make(map[string]*Vertex)}
		// Create vertices
		for _, api := range service.APIs {
			vertex := Vertex{Id: api.ID,
				Partition:  service.Name,
				Outgoing:   make(map[string]*Edge),
				Incoming: make(map[string]*Edge),
				Properties: make(map[string]float64)}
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
					SrcVertex:  src_vertex,
					DstVertex:  dst_vertex,
					Properties: properties}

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

func (tm *TopologyModifier) RemoveEdge(src_partition string, src_vertex string, 
		dst_partition string, dst_vertex string) {
	edge_id := GetEdgeId(src_vertex, dst_vertex)
	
	// Remove edge in caller
	delete(tm.Partitions[src_partition].Vertices[src_vertex].Outgoing, edge_id)
	// Remove edge in callee
	delete(tm.Partitions[dst_partition].Vertices[dst_vertex].Incoming, edge_id)

	// Remove edge in topology
	delete(tm.Edges, edge_id)
}

func (tm *TopologyModifier) RemoveVertex(partition string, vertex string) {
	// Remove all outgoing
	for _, edge := range tm.Partitions[partition].Vertices[vertex].Outgoing {
		tm.RemoveEdge(edge.SrcVertex.Partition, edge.SrcVertex.Id, 
			edge.DstVertex.Partition, edge.DstVertex.Id)
		
		// The destination vertex is now a dangling so remove it
		dst_vertex := tm.Vertices[edge.DstVertex.Id]
		n_incoming := len(dst_vertex.Incoming)
		if n_incoming == 0 {
			tm.RemoveVertex(dst_vertex.Partition, dst_vertex.Id)
		}
	}

	// Remove all incoming
	for _, edge := range tm.Partitions[partition].Vertices[vertex].Incoming {
		tm.RemoveEdge(edge.SrcVertex.Partition, edge.SrcVertex.Id, 
			edge.DstVertex.Partition, edge.DstVertex.Id)
	}

	// Remove this vertex
	delete(tm.Partitions[partition].Vertices, vertex)
	delete(tm.Vertices, vertex)
}

func (tm *TopologyModifier) RemovePartition(partition string) {
	for _, vertex := range tm.Partitions[partition].Vertices {
		tm.RemoveVertex(vertex.Partition, vertex.Id)
	}

	delete(tm.Partitions, partition)
}

func (tm *TopologyModifier) MergePartitions(partition1_name string, partition2_name string) {
	new_partition_name := partition1_name + "_" + partition2_name

	// Create vertex map
	vertices := map[string]*Vertex{}
	for _, vertex := range tm.Partitions[partition1_name].Vertices {
		vertices[vertex.Id] = vertex
	}

	for _, vertex := range tm.Partitions[partition2_name].Vertices {
		vertices[vertex.Id] = vertex
	}

	// Create new partition
	new_partition := Partition{Id: new_partition_name, Vertices: vertices}
	tm.Partitions[new_partition.Id] = &new_partition

	// Delete old partitions from topology modifier
	delete(tm.Partitions, partition1_name)
	delete(tm.Partitions, partition2_name)
}