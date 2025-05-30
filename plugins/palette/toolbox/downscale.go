package toolbox

import (
	"errors"
	"fmt"
	"slices"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

type CouplingPair struct {
	Score          int64
	Partition1 *topology.Partition
	Partition2 *topology.Partition
}

func DownscaleTopology(tm *topology.TopologyModifier, target int64) (*topology.Topology, error) {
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
		coupling := couplingRanking[0]
		fmt.Println(coupling.Partition1.Id)
		fmt.Println(coupling.Partition2.Id)
		tm.MergePartitions(coupling.Partition1.Id, coupling.Partition2.Id)
		if len(tm.Partitions) == int(target) {
			break
		}
	}

	return tm.RegenerateUpdatedTopology()

}

func compareCoupling(a *CouplingPair, b *CouplingPair) int {
	if a.Score == b.Score {
		return 0
	} else if a.Score <= b.Score {
		return -1
	} else {
		return 0
	}
}

func rankCoupling(tm *topology.TopologyModifier) []*CouplingPair {
	coupling_list := []*CouplingPair{}

	for _, partition1 := range tm.Partitions {
		for _, partition2 := range tm.Partitions {
			if partition1 == partition2 {
				continue
			}

			coupling := getCoupling(tm, partition1.Id, partition2.Id)
			index, _ := slices.BinarySearchFunc(coupling_list, &coupling, compareCoupling)
			coupling_list = slices.Insert(coupling_list, index, &coupling)
		}
	}

	return coupling_list
}

func getCoupling(tm *topology.TopologyModifier, partition1_name string, partition2_name string) CouplingPair {
	partition1 := tm.Partitions[partition1_name]
	partition2 := tm.Partitions[partition2_name]
	var score int64 = 0
	for _, vertex := range partition1.Vertices {
		for _, edge := range vertex.Outgoing {
			if edge.DstVertex.Id == partition2_name {
				score++
			}
		}

		for _, edge := range vertex.Incoming {
			if edge.SrcVertex.Id == partition2_name {
				score++
			}
		}
	}

	return CouplingPair{Score: score, Partition1: partition1, Partition2: partition2}
}
