package topology_test

import (
	"fmt"
	"testing"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"github.com/stretchr/testify/require"
)

func TestMerge(t *testing.T) {
	topo, err := topology.ParseTopology("simple_topo.json")
	require.NoError(t, err)
	tm, err := topology.NewTopologyModifier(topo)
	require.NoError(t, err)

	tm.Merge("parent", "child")
	merged_vertex, ok := tm.Services["parent_child"]
	fmt.Println(tm.Services)
	require.True(t, ok)
	require.Equal(t, len(tm.Services), 1)

	require.Equal(t, len(tm.Edges), 1)
	edge_name := topology.GetEdgeName(merged_vertex.Id, "parent_api", merged_vertex.Id, "child_api")
	_, ok = tm.Edges[edge_name]
	require.True(t, ok)
	
	require.Equal(t, len(tm.Ancestors), 0)

	require.Equal(t, len(tm.Graph), 1)
	_, ok = tm.Graph[merged_vertex.Id]
	require.True(t, ok)
	require.Equal(t, len(tm.Graph[merged_vertex.Id]), 0)

	require.Equal(t, len(merged_vertex.Edges), 1)
	for _, edge := range merged_vertex.Edges {
		require.Equal(t, edge.DstOperation, "child_api")
		require.Equal(t, edge.SrcOperation, "parent_api")
		require.Equal(t, edge.SrcVertex, merged_vertex.Id)
		require.Equal(t, edge.SrcVertex, merged_vertex.Id)
	}
	
	// API
	require.Equal(t, len(merged_vertex.APIs), 2)
	_, ok = merged_vertex.APIs["parent_api"]
	require.True(t, ok)
	_, ok = merged_vertex.APIs["child_api"]
	require.True(t, ok)
}

// func TestMergeMiddle(t *testing.T) {
// 	topo, err := topology.ParseTopology("many_services_topo.json")
// 	require.NoError(t, err)
// 	tm, err := topology.NewTopologyModifier(topo)
// 	require.NoError(t, err)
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