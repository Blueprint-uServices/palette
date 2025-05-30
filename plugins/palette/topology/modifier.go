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
	Outgoing   map[string]Edge
	Incoming   map[string]Edge
	Properties map[string]float64
}

type Partition struct {
	Id       string
	Vertices map[string]*Vertex
}

type TopologyModifier struct {
	Partitions map[string]Partition
	t          *Topology
}

func NewTopologyModifier(topo *Topology) (*TopologyModifier, error) {
	tm := &TopologyModifier{Partitions: make(map[string]Partition), t: topo}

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
			fmt.Println("  Outgoing: ")
			for _, edge := range vertex.Outgoing {
				fmt.Printf("    %s->%s\n", edge.SrcVertex.Id, edge.DstVertex.Id)
			}
			fmt.Println("  Incoming: ")
			for _, edge := range vertex.Incoming {
				fmt.Printf("    %s->%s\n", edge.SrcVertex.Id, edge.DstVertex.Id)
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
				Outgoing:   make(map[string]Edge),
				Incoming: make(map[string]Edge),
				Properties: make(map[string]float64)}
			partition.Vertices[vertex.Id] = &vertex
		}
		tm.Partitions[partition.Id] = partition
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
				src_vertex.Outgoing[edge.Id] = edge

				// Add incoming edge to dst
				dst_vertex.Incoming[edge.Id] = edge
			}
		}
	}

	return nil
}

func (tm *TopologyModifier) RemoveEdge(src_partition string, src_vertex string, 
		dst_partition string, dst_vertex string) {
	// Remove edge in caller
	caller_edge_id := GetEdgeId(src_vertex, dst_vertex)
	delete(tm.Partitions[src_partition].Vertices[src_vertex].Outgoing, caller_edge_id)

	// Remove edge in callee
	callee_edge_id := GetEdgeId(src_vertex, dst_vertex)
	delete(tm.Partitions[dst_partition].Vertices[dst_vertex].Incoming, callee_edge_id)
}

func (tm *TopologyModifier) RemoveVertex(partition string, vertex string) {
	// Remove all outgoing
	for _, edge := range tm.Partitions[partition].Vertices[vertex].Outgoing {
		tm.RemoveEdge(edge.SrcVertex.Partition, edge.SrcVertex.Id, 
			edge.DstVertex.Partition, edge.DstVertex.Id)
	}

	// Remove all incoming
	for _, edge := range tm.Partitions[partition].Vertices[vertex].Incoming {
		tm.RemoveEdge(edge.SrcVertex.Partition, edge.SrcVertex.Id, 
			edge.DstVertex.Partition, edge.DstVertex.Id)
	}

	// Remove this vertex
	delete(tm.Partitions[partition].Vertices, vertex)
}

func (tm *TopologyModifier) RemovePartition(partition string) {
	for _, vertex := range tm.Partitions[partition].Vertices {
		tm.RemoveVertex(vertex.Partition, vertex.Id)
	}
}

func (tm *TopologyModifier) MergePartitions(partition1_name string, partition2_name string) {
	new_partition_name := partition1_name + "_" + partition2_name

	// TODO: Handle API name collisions
	// tm.handleCollisions(partition1_name, partition2_name)
	
	// Create new vertices and edges
	new_vertices := make(map[string]*Vertex)
	tm.connectNewVertices(partition1_name, new_partition_name, new_vertices)
	tm.connectNewVertices(partition2_name, new_partition_name, new_vertices)

	// Create new partition
	new_partition := Partition{Id: new_partition_name, Vertices: new_vertices}
	tm.Partitions[new_partition.Id] = new_partition

	// Delete old partitions
	tm.RemovePartition(partition1_name)
	tm.RemovePartition(partition2_name)
}

func (tm *TopologyModifier) connectNewVertices(partition_name string, new_partition_name string, 
		vertices_map map[string]*Vertex) {
	for _, vertex := range tm.Partitions[partition_name].Vertices {
		new_vertex := Vertex{Id: vertex.Id, 
			Partition: new_partition_name, 
			Outgoing: make(map[string]Edge), 
			Incoming: make(map[string]Edge), 
			Properties: vertex.Properties}
		vertices_map[new_vertex.Id] = &new_vertex

		tm.connectOutgoing(&new_vertex, vertex.Outgoing, vertices_map)
		tm.connectIncoming(&new_vertex, vertex.Incoming, vertices_map)
	}
}

func (tm *TopologyModifier) connectOutgoing(new_vertex *Vertex, 
		outgoing map[string]Edge, new_vertices map[string]*Vertex) {
		for _, edge := range outgoing {
			new_edge := Edge{Id: edge.Id, 
				SrcVertex: new_vertices[edge.SrcVertex.Id], 
				DstVertex: new_vertices[edge.DstVertex.Id],
				Properties: edge.Properties}
			// Add edge to new vertex
			new_vertex.Outgoing[new_edge.Id] = new_edge
			// Add edge to callee
			callee := tm.Partitions[edge.DstVertex.Partition].Vertices[edge.DstVertex.Id]
			callee.Incoming[new_edge.Id] = new_edge
		}
}

func (tm *TopologyModifier) connectIncoming(new_vertex *Vertex, 
		incoming map[string]Edge, new_vertices map[string]*Vertex) {
	for _, edge := range incoming {
			new_edge := Edge{Id: edge.Id, 
				SrcVertex: new_vertices[edge.SrcVertex.Id], 
				DstVertex: new_vertices[edge.DstVertex.Id],
				Properties: edge.Properties}
			// Add edge to new vertex
			new_vertex.Incoming[new_edge.Id] = new_edge
			// Add edge to caller
			caller := tm.Partitions[edge.SrcVertex.Partition].Vertices[edge.SrcVertex.Id]
			caller.Outgoing[new_edge.Id] = new_edge
		}
}