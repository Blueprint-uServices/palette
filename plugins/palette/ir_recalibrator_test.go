package palette

import (
	"testing"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func TestModelNetworkMediansByClass(t *testing.T) {
	network := ModelNetwork([]topology.GCMNetworkOverheadInfo{
		{Name: "one table", Quantiles: []float64{0, 2, 10}},
		{Name: "two tables", Quantiles: []float64{0, 10}, SlowQuantiles: []float64{100, 200}},
		{Name: "too short", Quantiles: []float64{3}},
	})
	want := map[string]ClassNetwork{"one table": {2, 2}, "two tables": {5, 150}}
	if len(network) != len(want) {
		t.Fatalf("got %v, want %v", network, want)
	}
	for name, w := range want {
		if network[name] != w {
			t.Errorf("%s: got %v, want %v", name, network[name], w)
		}
	}
}

func TestEntryAPIsLeavesOutCalledAPIs(t *testing.T) {
	topo := &topology.Topology{Services: []topology.Service{{Name: "front", APIs: []topology.API{
		{Name: "Entry", ID: "e", Outcalls: []topology.Outcall{{ID: "m"}}},
		{Name: "Merged", ID: "m"},
	}}}}
	if got := EntryAPIs(topo, "front"); len(got) != 1 || got[0] != "Entry" {
		t.Fatalf("got %v, want [Entry]", got)
	}
}
