package toolbox_test

import (
	"fmt"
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

	new_topo, err := toolbox.DownscaleTopology(tm, 1)
	require.NoError(t, err)
	fmt.Println(new_topo)
}
