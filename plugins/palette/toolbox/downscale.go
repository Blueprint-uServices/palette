package toolbox

import (
	"errors"
	"github.com/blueprint-uservices/palette/plugins/palette/timing"
	"slices"
	"sort"
	"strings"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

type CouplingPair struct {
	Score      int64
	Partition1 *topology.Partition
	Partition2 *topology.Partition
}

func DownscaleTopology(tm *topology.TopologyModifier, target int64, maxVerticesLimit int64) (*topology.Topology, error) {
	defer timing.Start("topology", "downscale")(map[string]any{"services_before": len(tm.Partitions), "target": target})
	// Return error if user asks to downscale to 0
	if target == 0 {
		return nil, errors.New("Can't downscale to 0")
	}

	if target > int64(len(tm.Partitions)) {
		return tm.RegenerateUpdatedTopology()
	}

	// Use most tightly coupled services as candidates for merging
	for len(tm.Partitions) > int(target) {
		// TODO: Dont recompute ranking at every iteration
		couplingRanking := rankCoupling(tm)
		coupling := firstMergeable(couplingRanking, maxVerticesLimit)
		if coupling == nil {
			break
		}
		tm.MergePartitions(coupling.Partition1.Id, coupling.Partition1.FullId, coupling.Partition2.Id, coupling.Partition2.FullId)
		if len(tm.Partitions) == int(target) {
			break
		}
	}

	return tm.RegenerateUpdatedTopology()

}

func firstMergeable(ranking []*CouplingPair, maxAPIs int64) *CouplingPair {
	for _, coupling := range ranking {
		if maxAPIs <= 0 {
			return coupling
		}
		merged := int64(len(coupling.Partition1.Vertices) + len(coupling.Partition2.Vertices))
		if merged <= maxAPIs {
			return coupling
		}
	}
	return nil
}

func compareCoupling(a *CouplingPair, b *CouplingPair) int {
	switch {
	case a.Score > b.Score:
		return -1
	case a.Score < b.Score:
		return 1
	case a.Partition1.Id != b.Partition1.Id:
		return strings.Compare(a.Partition1.Id, b.Partition1.Id)
	default:
		return strings.Compare(a.Partition2.Id, b.Partition2.Id)
	}
}

func rankCoupling(tm *topology.TopologyModifier) []*CouplingPair {
	partition_ids := make([]string, 0, len(tm.Partitions))
	for id := range tm.Partitions {
		partition_ids = append(partition_ids, id)
	}
	sort.Strings(partition_ids)

	coupling_list := []*CouplingPair{}
	for i, partition1_name := range partition_ids {
		// getCoupling already counts edges in both directions, so each
		// unordered pair only needs to be visited once.
		for _, partition2_name := range partition_ids[i+1:] {
			coupling := getCoupling(tm, partition1_name, partition2_name)
			coupling_list = append(coupling_list, &coupling)
		}
	}

	slices.SortFunc(coupling_list, compareCoupling)

	return coupling_list
}

func getCoupling(tm *topology.TopologyModifier, partition1_name string, partition2_name string) CouplingPair {
	partition1 := tm.Partitions[partition1_name]
	partition2 := tm.Partitions[partition2_name]
	var score int64 = 0
	for _, vertex := range partition1.Vertices {
		for _, edge := range vertex.Outgoing {
			if edge.DstVertex.Partition == partition2_name {
				score++
			}
		}

		for _, edge := range vertex.Incoming {
			if edge.SrcVertex.Partition == partition2_name {
				score++
			}
		}
	}

	return CouplingPair{Score: score, Partition1: partition1, Partition2: partition2}
}
