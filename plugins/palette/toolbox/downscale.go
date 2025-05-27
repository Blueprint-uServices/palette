package toolbox

import "github.com/blueprint-uservices/palette/plugins/palette/topology"

func DownscaleTopology(topo_modifier *topology.TopologyModifier, target_nodes int64) (*topology.Topology, error) {
	// TODO: Perform operations on the topology to scale it down to a topology of size target nodes

	return topo_modifier.RegenerateUpdatedTopology()
}
