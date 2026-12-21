package toolbox

import (
	"container/heap"
	"errors"
	"sort"
	"strings"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

// DownscaleTopologyIncremental merges the same pairs in the same order as DownscaleTopology, but keeps the coupling
// scores up to date across merges instead of rescoring every pair before each merge, so it is faster on large topologies.
func DownscaleTopologyIncremental(tm *topology.TopologyModifier, target int64, maxVerticesLimit int64) (*topology.Topology, error) {
	// Return error if user asks to downscale to 0
	if target == 0 {
		return nil, errors.New("Can't downscale to 0")
	}

	if target > int64(len(tm.Partitions)) {
		return tm.RegenerateUpdatedTopology()
	}

	// Use most tightly coupled services as candidates for merging
	c := newCouplings(tm)
	for len(tm.Partitions) > int(target) {
		coupling := c.firstMergeable(maxVerticesLimit)
		if coupling == nil {
			break
		}
		c.merge(coupling)
		if len(tm.Partitions) == int(target) {
			break
		}
	}

	return tm.RegenerateUpdatedTopology()

}

// couplings keeps the coupling score of every pair of partitions up to date across merges, so a merge does not
// rescore every pair. The score of a pair is the number of edges between the two partitions, in either direction.
// Merging B into A gives each other partition C the score A-C plus B-C; no other pair changes.
type couplings struct {
	tm     *topology.TopologyModifier
	scores map[string]map[string]int64 // symmetric; pairs without edges are absent
	ranked pairHeap                    // pairs with edges, ranked as compareCoupling; holds stale entries
}

type rankedPair struct {
	score    int64
	id1, id2 string // id1 < id2
}

func newCouplings(tm *topology.TopologyModifier) *couplings {
	c := &couplings{tm: tm, scores: map[string]map[string]int64{}}
	for id, partition := range tm.Partitions {
		for _, vertex := range partition.Vertices {
			for _, edge := range vertex.Outgoing {
				if other := edge.DstVertex.Partition; other != id {
					c.add(id, other, 1)
					c.add(other, id, 1)
				}
			}
		}
	}
	for id1, row := range c.scores {
		for id2, score := range row {
			if id1 < id2 {
				c.ranked = append(c.ranked, rankedPair{score, id1, id2})
			}
		}
	}
	heap.Init(&c.ranked)
	return c
}

func (c *couplings) add(id1, id2 string, score int64) {
	if c.scores[id1] == nil {
		c.scores[id1] = map[string]int64{}
	}
	c.scores[id1][id2] += score
}

// firstMergeable returns the first pair in the ranking whose merged partition holds at most maxAPIs vertices, or
// any pair when maxAPIs <= 0. Pairs with edges rank first, by score and then by ids; pairs without edges follow,
// by ids. A pair over the cap is dropped for good, since partitions only grow.
func (c *couplings) firstMergeable(maxAPIs int64) *CouplingPair {
	for c.ranked.Len() > 0 {
		top := heap.Pop(&c.ranked).(rankedPair)
		p1, p2 := c.tm.Partitions[top.id1], c.tm.Partitions[top.id2]
		if p1 == nil || p2 == nil || c.scores[top.id1][top.id2] != top.score {
			continue // stale: a partition was merged away, or the pair has been ranked again with a higher score
		}
		if fits(p1, p2, maxAPIs) {
			return &CouplingPair{Score: top.score, Partition1: p1, Partition2: p2}
		}
	}

	ids := make([]string, 0, len(c.tm.Partitions))
	for id := range c.tm.Partitions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for i, id1 := range ids {
		for _, id2 := range ids[i+1:] {
			p1, p2 := c.tm.Partitions[id1], c.tm.Partitions[id2]
			if c.scores[id1][id2] == 0 && fits(p1, p2, maxAPIs) {
				return &CouplingPair{Score: 0, Partition1: p1, Partition2: p2}
			}
		}
	}
	return nil
}

func fits(p1, p2 *topology.Partition, maxAPIs int64) bool {
	return maxAPIs <= 0 || int64(len(p1.Vertices)+len(p2.Vertices)) <= maxAPIs
}

// merge merges Partition2 into Partition1, which keeps its id, and rescores the pairs of the merged partition.
func (c *couplings) merge(pair *CouplingPair) {
	id1, id2 := pair.Partition1.Id, pair.Partition2.Id
	c.tm.MergePartitions(id1, pair.Partition1.FullId, id2, pair.Partition2.FullId)

	for other, score := range c.scores[id2] {
		delete(c.scores[other], id2)
		if other == id1 {
			continue
		}
		c.add(id1, other, score)
		c.add(other, id1, score)
		lo, hi := id1, other
		if hi < lo {
			lo, hi = hi, lo
		}
		heap.Push(&c.ranked, rankedPair{c.scores[id1][other], lo, hi})
	}
	delete(c.scores, id2)
}

type pairHeap []rankedPair

func (h pairHeap) Len() int { return len(h) }
func (h pairHeap) Less(i, j int) bool {
	a, b := h[i], h[j]
	switch {
	case a.score != b.score:
		return a.score > b.score
	case a.id1 != b.id1:
		return strings.Compare(a.id1, b.id1) < 0
	default:
		return strings.Compare(a.id2, b.id2) < 0
	}
}
func (h pairHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *pairHeap) Push(x any)   { *h = append(*h, x.(rankedPair)) }
func (h *pairHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}
