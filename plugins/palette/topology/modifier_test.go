package topology_test

import (
	"testing"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"github.com/stretchr/testify/require"
)

func TestMerge(t *testing.T) {
	topo, err := topology.ParseTopology("../../../examples/tests/many_services_topo.json")
	require.NoError(t, err)
	tm, err := topology.NewTopologyModifier(topo)
	require.NoError(t, err)
	tm.RemovePartition("middle1", true)
	tm.PrintGraph()
}

func TestMergePartitionsAndRegenerate(t *testing.T) {
	topo, err := topology.ParseTopology("../../../examples/tests/simple_topo.json")
	require.NoError(t, err)
	tm, err := topology.NewTopologyModifier(topo)
	require.NoError(t, err)

	tm.MergePartitions("parent", tm.Partitions["parent"].FullId, "child", tm.Partitions["child"].FullId)

	new_topo, err := tm.RegenerateUpdatedTopology()
	require.NoError(t, err)

	require.Equal(t, 1, len(new_topo.Services))
	service := new_topo.Services[0]
	// The merged partition keeps the first partition's name; see MergePartitions.
	require.Equal(t, "parent", service.Name)
	require.Equal(t, 2, len(service.APIs))

	apis := make(map[string]topology.API)
	for _, api := range service.APIs {
		apis[api.ID] = api
	}

	parent_api, ok := apis["parent_api_id"]
	require.True(t, ok)
	require.Equal(t, "parent_api", parent_api.Name)
	require.Equal(t, 10, parent_api.Calls)
	require.Equal(t, 1.0, parent_api.Exec)
	require.Equal(t, 1, len(parent_api.Outcalls))
	require.Equal(t, "child_api_id", parent_api.Outcalls[0].ID)
	require.Equal(t, "child_api", parent_api.Outcalls[0].APIName)
	// The callee now lives in the merged partition - the outcall is local.
	require.Equal(t, "parent", parent_api.Outcalls[0].ServiceName)
	require.Equal(t, 100, parent_api.Outcalls[0].Probability)
	// It was remote before the merge, so it keeps the callee's original service.
	require.Equal(t, "parent", parent_api.Origin)
	require.Equal(t, "child", parent_api.Outcalls[0].Origin)

	child_api, ok := apis["child_api_id"]
	require.True(t, ok)
	require.Equal(t, "child_api", child_api.Name)
	require.Equal(t, 100, child_api.Calls)
	require.Equal(t, 10.0, child_api.Exec)
	require.Equal(t, 0, len(child_api.Outcalls))
	require.Equal(t, "child", child_api.Origin)

	// A topology that is merged again keeps the services its APIs came from.
	tm2, err := topology.NewTopologyModifier(new_topo)
	require.NoError(t, err)
	again, err := tm2.RegenerateUpdatedTopology()
	require.NoError(t, err)
	for _, api := range again.Services[0].APIs {
		require.Equal(t, apis[api.ID].Origin, api.Origin)
	}
}

// func TestMerge(t *testing.T) {
// 	topo, err := topology.ParseTopology("../../../examples/tests/simple_topo.json")
// 	require.NoError(t, err)
// 	tm, err := topology.NewTopologyModifier(topo)
// 	require.NoError(t, err)

// 	tm.Merge("parent", "child")
// 	require.Equal(t, 1, len(tm.Services))
// 	merged_vertex, ok := tm.Services["parent_child"]
// 	require.True(t, ok)

// 	require.Equal(t, 1, len(tm.Edges))
// 	edge_name := topology.GetEdgeName(merged_vertex.Id, "parent_api", merged_vertex.Id, "child_api")
// 	_, ok = tm.Edges[edge_name]
// 	require.True(t, ok)

// 	require.Equal(t, 0, len(tm.Ancestors))

// 	require.Equal(t, 0, len(tm.Graph))
// 	_, ok = tm.Graph[merged_vertex.Id]

// 	require.Equal(t, len(merged_vertex.Edges), 1)
// 	for _, edge := range merged_vertex.Edges {
// 		require.Equal(t, "child_api", edge.DstOperation)
// 		require.Equal(t, "parent_api", edge.SrcOperation)
// 		require.Equal(t, merged_vertex.Id, edge.SrcVertex)
// 		require.Equal(t, merged_vertex.Id, edge.SrcVertex)
// 	}

// 	// API
// 	require.Equal(t, 2, len(merged_vertex.APIs))
// 	_, ok = merged_vertex.APIs["parent_api"]
// 	require.True(t, ok)
// 	_, ok = merged_vertex.APIs["child_api"]
// 	require.True(t, ok)
// }

// func TestMergeMiddleLeaf(t *testing.T) {
// 	topo, err := topology.ParseTopology("../../../examples/tests/many_services_topo.json")
// 	require.NoError(t, err)
// 	tm, err := topology.NewTopologyModifier(topo)
// 	require.NoError(t, err)

// 	tm.Merge("middle2", "leaf")
// 	require.Equal(t, len(tm.Services), 3)
// 	merged_vertex, ok := tm.Services["middle2_leaf"]
// 	require.True(t, ok)
// 	_, ok = tm.Services["root"]
// 	require.True(t, ok)
// 	_, ok = tm.Services["middle1"]
// 	require.True(t, ok)

// 	require.Equal(t, 3, len(tm.Edges))
// 	edge_name := topology.GetEdgeName(merged_vertex.Id, "middle2_api", merged_vertex.Id, "leaf_api")
// 	edge, ok := tm.Edges[edge_name]
// 	require.True(t, ok)
// 	require.NotNil(t, edge)
// 	edge_name = topology.GetEdgeName("root", "root_api", "middle1", "middle1_api")
// 	edge, ok = tm.Edges[edge_name]
// 	require.True(t, ok)
// 	require.NotNil(t, edge)
// 	edge_name = topology.GetEdgeName("middle1", "middle1_api", merged_vertex.Id, "middle2_api")
// 	edge, ok = tm.Edges[edge_name]
// 	require.True(t, ok)
// 	require.NotNil(t, edge)

// 	require.Equal(t, 2, len(tm.Ancestors))
// 	_, ok = tm.Ancestors[merged_vertex.Id]
// 	require.True(t, ok)
// 	_, ok = tm.Ancestors[merged_vertex.Id]["middle1"]
// 	require.True(t, ok)
// 	_, ok = tm.Ancestors["middle1"]
// 	require.True(t, ok)
// 	_, ok = tm.Ancestors["middle1"]["root"]
// 	require.True(t, ok)

// 	require.Equal(t, 2, len(tm.Graph))
// 	_, ok = tm.Graph[merged_vertex.Id]
// 	require.False(t, ok)
// 	_, ok = tm.Graph["root"]
// 	require.True(t, ok)
// 	require.Equal(t, 1, len(tm.Graph["root"]))
// 	_, ok = tm.Graph["root"]["middle1"]
// 	require.True(t, ok)
// 	_, ok = tm.Graph["middle1"]
// 	require.True(t, ok)
// 	require.Equal(t, 1, len(tm.Graph["middle1"]))

// 	require.Equal(t, 1, len(merged_vertex.Edges))
// 	for _, edge := range merged_vertex.Edges {
// 		require.Equal(t, "middle2_api", edge.SrcOperation)
// 		require.Equal(t, "leaf_api", edge.DstOperation)
// 		require.Equal(t, merged_vertex.Id, edge.SrcVertex)
// 		require.Equal(t, merged_vertex.Id, edge.DstVertex)
// 	}

// 	require.Equal(t, 2, len(merged_vertex.APIs))
// 	_, ok = merged_vertex.APIs["middle2_api"]
// 	require.True(t, ok)
// 	_, ok = merged_vertex.APIs["leaf_api"]
// 	require.True(t, ok)
// }

// func TestMergeMiddleMiddle(t *testing.T) {
// 	topo, err := topology.ParseTopology("../../../examples/tests/many_services_topo.json")
// 	require.NoError(t, err)
// 	tm, err := topology.NewTopologyModifier(topo)
// 	require.NoError(t, err)

// 	tm.Merge("middle2", "middle1")
// 	require.Equal(t, len(tm.Services), 3)
// 	merged_vertex, ok := tm.Services["middle2_middle1"]
// 	require.True(t, ok)
// 	_, ok = tm.Services["root"]
// 	require.True(t, ok)
// 	_, ok = tm.Services["leaf"]
// 	require.True(t, ok)

// 	require.Equal(t, 3, len(tm.Edges))
// 	edge_name := topology.GetEdgeName(merged_vertex.Id, "middle2_api", "leaf", "leaf_api")
// 	edge, ok := tm.Edges[edge_name]
// 	require.True(t, ok)
// 	require.NotNil(t, edge)
// 	edge_name = topology.GetEdgeName("root", "root_api", merged_vertex.Id, "middle1_api")
// 	edge, ok = tm.Edges[edge_name]
// 	require.True(t, ok)
// 	require.NotNil(t, edge)
// 	edge_name = topology.GetEdgeName(merged_vertex.Id, "middle1_api", merged_vertex.Id, "middle2_api")
// 	edge, ok = tm.Edges[edge_name]
// 	require.True(t, ok)
// 	require.NotNil(t, edge)

// 	require.Equal(t, 2, len(tm.Ancestors))
// 	_, ok = tm.Ancestors[merged_vertex.Id]
// 	require.True(t, ok)
// 	_, ok = tm.Ancestors[merged_vertex.Id]["root"]
// 	require.True(t, ok)
// 	_, ok = tm.Ancestors["leaf"]
// 	require.True(t, ok)
// 	_, ok = tm.Ancestors["leaf"][merged_vertex.Id]
// 	require.True(t, ok)

// 	require.Equal(t, 3, len(tm.Graph))
// 	_, ok = tm.Graph[merged_vertex.Id]
// 	require.True(t, ok)
// 	require.Equal(t, 1, len(tm.Graph[merged_vertex.Id]))
// 	_, ok = tm.Graph[merged_vertex.Id]["leaf"]
// 	require.True(t, ok)
// 	_, ok = tm.Graph["root"]
// 	require.True(t, ok)
// 	require.Equal(t, 1, len(tm.Graph["root"]))
// 	_, ok = tm.Graph["root"][merged_vertex.Id]
// 	require.True(t, ok)

// 	require.Equal(t, 2, len(merged_vertex.Edges))
// 	edge_name = topology.GetEdgeName(merged_vertex.Id, "middle1_api", merged_vertex.Id, "middle2_api")
// 	edge = merged_vertex.Edges[edge_name]
// 	require.Equal(t, "middle1_api", edge.SrcOperation)
// 	require.Equal(t, "middle2_api", edge.DstOperation)
// 	require.Equal(t, merged_vertex.Id, edge.SrcVertex)
// 	require.Equal(t, merged_vertex.Id, edge.DstVertex)
// 	edge_name = topology.GetEdgeName(merged_vertex.Id, "middle2_api", "leaf", "leaf_api")
// 	edge = merged_vertex.Edges[edge_name]
// 	require.Equal(t, "middle2_api", edge.SrcOperation)
// 	require.Equal(t, "leaf_api", edge.DstOperation)
// 	require.Equal(t, merged_vertex.Id, edge.SrcVertex)
// 	require.Equal(t, "leaf", edge.DstVertex)

// 	require.Equal(t, 2, len(merged_vertex.APIs))
// 	_, ok = merged_vertex.APIs["middle1_api"]
// 	require.True(t, ok)
// 	_, ok = merged_vertex.APIs["middle2_api"]
// 	require.True(t, ok)
// }

// func TestMergeManyAncestors(t *testing.T) {
// 	topo, err := topology.ParseTopology("many_ancestors_topo.json")
// 	require.NoError(t, err)
// 	tm, err := topology.NewTopologyModifier(topo)
// 	require.NoError(t, err)
// }

// func TestRemove(t *testing.T) {
// 	topo, err := topology.ParseTopology("simple_topo.json")
// 	require.NoError(t, err)
// 	tm, err := topology.NewTopologyModifier(topo)
// 	require.NoError(t, err)

// 	tm.Remove("child", false)

// 	require.Equal(t, len(tm.Services), 1)
// 	root, ok := tm.Services["parent"]
// 	require.True(t, ok)
// 	require.Empty(t, root.Edges)
// }

// func TestRemoveMiddle(t *testing.T) {
// 	topo, err := topology.ParseTopology("many_services_topo.json")
// 	require.NoError(t, err)
// 	tm, err := topology.NewTopologyModifier(topo)
// 	require.NoError(t, err)
// }

// func TestRemoveManyAncestors(t *testing.T) {
// 	topo, err := topology.ParseTopology("many_ancestors_topo.json")
// 	require.NoError(t, err)
// 	tm, err := topology.NewTopologyModifier(topo)
// 	require.NoError(t, err)
// }
