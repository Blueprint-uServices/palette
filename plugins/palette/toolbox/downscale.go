package toolbox

import (
	"errors"
	"slices"
	"strings"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

type CouplingPair struct {
	Score      int64
	Partition1 *topology.Partition
	Partition2 *topology.Partition
}

func DownscaleTopology(tm *topology.TopologyModifier, target int64, maxAPIs int64) (*topology.Topology, error) {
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
		coupling := firstMergeable(couplingRanking, maxAPIs)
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
	scores := make(map[[2]string]int64)
	for _, edge := range tm.Edges {
		src, dst := edge.SrcVertex.Partition, edge.DstVertex.Partition
		if src == dst {
			continue
		}
		// Counted once against the unordered pair
		if src > dst {
			src, dst = dst, src
		}
		scores[[2]string{src, dst}]++
	}

	coupling_list := make([]*CouplingPair, 0, len(scores))
	for pair, score := range scores {
		coupling_list = append(coupling_list, &CouplingPair{
			Score:      score,
			Partition1: tm.Partitions[pair[0]],
			Partition2: tm.Partitions[pair[1]],
		})
	}

	slices.SortFunc(coupling_list, compareCoupling)

	return coupling_list
}
