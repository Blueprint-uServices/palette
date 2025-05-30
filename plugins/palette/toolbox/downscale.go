package toolbox

import (
	"errors"
	"fmt"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func DownscaleTopology(tm *topology.TopologyModifier, target_nodes int64) (*topology.Topology, error) {
	// TODO: Perform operations on the topology to scale it down to a topology of size target nodes
	// Return error if user asks to downscale to 0
	if target_nodes == 0 {
		return nil, errors.New("Can't downscale to 0")
	}

	if target_nodes > int64(len(tm.Services)) {
		return tm.RegenerateUpdatedTopology()
	}

	// Find topology tree roots
	roots, err := findRoots(tm)
	if err != nil {
		return nil, err
	}

	// depths := getDepths(tm, roots)

	// Iteratively merge deepest leaves
	// err = mergeLeaves(tm, roots, depths, target_nodes)
	err = mergeLeaves(tm, roots, target_nodes)
	if err != nil {
		return nil, err
	}

	return tm.RegenerateUpdatedTopology()
}

func getDepths(tm *topology.TopologyModifier, roots []*topology.Vertex) map[string][]map[string]*topology.Vertex {
	depths := make(map[string][]map[string]*topology.Vertex)
	return depths
}

// func mergeLeaves(tm *topology.TopologyModifier, roots []*topology.Vertex,
//
//	depths map[string][]map[string]*topology.Vertex , target_nodes int64) error {
func mergeLeaves(tm *topology.TopologyModifier, roots []*topology.Vertex, target_nodes int64) error {
	n := int64(len(tm.Services))

	fmt.Println(roots)
	// Merge leaves with parent until we reach target
	for n > target_nodes {
		fmt.Println("here0")
		for _, root := range roots {
			fmt.Println("here1")
			// Find deepest leaf of tree
			// root_depths := depths[root.Id]
			// leaf, depth, err := findLeaf(tm, root_depths)
			// if err != nil {
			// 	return err
			// }
			fmt.Println("going to find leaf")
			leaf, err := findLeaf(tm, root)
			if err != nil {
				return err
			}
			fmt.Println("found leaf")
			fmt.Println(leaf)

			// Get any ancestor for now
			var ancestor *topology.Vertex = nil
			ancestors := tm.Ancestors[leaf.Id]
			for name, valid := range ancestors {
				if valid {
					ancestor = tm.Services[name]
					break
				}
			}

			// Go to next tree because this tree has no more ancestors
			if ancestor == nil {
				fmt.Println("go to next tree")
				continue
			}

			// Merge leaf with ancestor
			fmt.Println("going to merge")
			tm.Merge(leaf.Id, ancestor.Id)
			if err != nil {
				return err
			}
			fmt.Println("merged")

			// Remove ancestor from depth map
			// delete(root_depths[depth], ancestor.Id)

			// Return when we reach the target number of nodes
			n -= 1
			fmt.Println(n)
			if n == target_nodes {
				return nil
			}
		}
	}

	return nil
}

func findRoots(tm *topology.TopologyModifier) ([]*topology.Vertex, error) {
	roots := []*topology.Vertex{}

	for service := range tm.Services {
		// If it has no ancestors it is a root node
		is_root := true
		for _, val := range tm.Ancestors[service] {
			if val {
				is_root = false
				break
			}
		}

		if is_root {
			roots = append(roots, tm.Services[service])
		}
	}

	return roots, nil
}

// func findLeaf(tm *topology.TopologyModifier, depths []map[string]*topology.Vertex) (*topology.Vertex, int, error) {
// 	max_depth := len(depths) - 1

// 	for i := max_depth; i >= 0; i-- {
// 		for v_name, vertex := range depths[i] {
// 			// Check if this leaf hasn't been merged already
// 			if _, ok := tm.Services[v_name]; !ok {
// 				delete(depths[i], v_name)
// 				continue
// 			}

// 			delete(depths[i], v_name)
// 			return vertex, i, nil
// 		}
// 	}

// 	return nil, 0, errors.New("no leaf found")
// }

func findLeaf(tm *topology.TopologyModifier, root *topology.Vertex) (*topology.Vertex, error) {
	edges := []*topology.Edge{}
	for _, edge := range root.Outgoing {
		edges = append(edges, edge)
	}

	for len(edges) > 0 {
		edge := edges[0]
		vertex := tm.Services[edge.DstVertex]

		for _, next_edge := range vertex.Edges {
			edges = append(edges, next_edge)
		}

		edges = edges[1:]
		if len(edges) == 0 {
			return tm.Services[edge.SrcVertex], nil
		}
	}

	return nil, errors.New("no leaf found")
}
