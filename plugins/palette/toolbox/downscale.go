package toolbox

import (
	"errors"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func DownscaleTopology(tm *topology.TopologyModifier, target_nodes int64) (*topology.Topology, error) {
	// TODO: Perform operations on the topology to scale it down to a topology of size target nodes
	// Find topology tree roots
	roots, err := findRoots(tm)
	if err != nil {
		return nil, err
	}

	// Iteratively merge deepest leaves
	err = mergeLeaves(tm, roots, target_nodes)
	if err != nil {
		return nil, err
	}

	return tm.RegenerateUpdatedTopology()
}

func mergeLeaves(tm *topology.TopologyModifier, roots []*topology.Vertex, target_nodes int64) error {
	n := int64(len(tm.Services))

	// Merge leaves with parent until we reach target
	for n > target_nodes {
		for _, root := range roots {
			// Find deepest leaf of tree
			leaf, err := findLeaf(tm, root)
			if err != nil {
				return err
			}

			// Get any ancestor for now
			var ancestor *topology.Vertex = nil;
			ancestors := tm.Ancestors[leaf.Id]
			for name, valid := range ancestors {
				if valid {
					ancestor = tm.Services[name]
					break
				}
			}

			// Go to next tree because this tree has no more ancestors
			if ancestor == nil {
				continue
			}

			// Merge leaf with ancestor
			_, err = tm.Merge(leaf.Id, ancestor.Id)
			if err != nil {
				return err
			}

			// Return when we reach the target number of nodes
			n -= 1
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

func findLeaf(tm *topology.TopologyModifier, root *topology.Vertex) (*topology.Vertex, error) {
	edges := []*topology.Edge{}
	for _, edge := range root.Edges {
		edges = append(edges, edge)
	}

	for len(edges) > 0 {
		edge := edges[0]
		vertex := tm.Services[edge.SrcVertex]

		for _, next_edge := range vertex.Edges {
			edges = append(edges, next_edge)
		}

		edges = edges[1:]
		if len(edges) == 0 {
			return vertex, nil
		}
	}

	return nil, errors.New("no leaf found")
}
