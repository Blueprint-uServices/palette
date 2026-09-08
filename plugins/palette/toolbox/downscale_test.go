package toolbox_test

import (
	"testing"

	"github.com/blueprint-uservices/palette/plugins/palette/toolbox"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"github.com/stretchr/testify/require"
)

func TestDownscaleSimple(t *testing.T) {
	topo, err := topology.ParseTopology("../../../examples/tests/simple_topo.json")
	require.NoError(t, err)
	tm, err := topology.NewTopologyModifier(topo)
	require.NoError(t, err)

	new_topo, err := toolbox.DownscaleTopology(tm, 1, 0)
	require.NoError(t, err)

	require.Equal(t, 1, len(new_topo.Services))
	service := new_topo.Services[0]
	require.Equal(t, "child_parent", service.Name)

	api_ids := make(map[string]bool)
	for _, api := range service.APIs {
		api_ids[api.ID] = true
	}
	require.True(t, api_ids["parent_api_id"])
	require.True(t, api_ids["child_api_id"])
}

func TestDownscaleIsDeterministic(t *testing.T) {
	var names []string
	for i := 0; i < 25; i++ {
		topo, err := topology.ParseTopology("../../../examples/tests/many_services_topo.json")
		require.NoError(t, err)
		tm, err := topology.NewTopologyModifier(topo)
		require.NoError(t, err)

		merged, err := toolbox.DownscaleTopology(tm, 1, 0)
		require.NoError(t, err)
		require.Len(t, merged.Services, 1)
		names = append(names, merged.Services[0].Name)
	}

	for i, name := range names {
		require.Equal(t, names[0], name,
			"run %d produced merged service %q, run 0 produced %q", i, name, names[0])
	}
}

// TestDownscalePartialTarget checks merging stops at the requested count.
func TestDownscalePartialTarget(t *testing.T) {
	topo, err := topology.ParseTopology("../../../examples/tests/many_services_topo.json")
	require.NoError(t, err)
	require.Len(t, topo.Services, 4)

	tm, err := topology.NewTopologyModifier(topo)
	require.NoError(t, err)

	merged, err := toolbox.DownscaleTopology(tm, 2, 0)
	require.NoError(t, err)
	require.Len(t, merged.Services, 2)

	// Every original API must survive the merge.
	api_ids := make(map[string]bool)
	for _, service := range merged.Services {
		for _, api := range service.APIs {
			api_ids[api.ID] = true
		}
	}
	for _, want := range []string{"root_api_id", "middle1_api_id", "middle2_api_id", "leaf_api_id"} {
		require.True(t, api_ids[want], "API %s was lost during downscaling", want)
	}
}
