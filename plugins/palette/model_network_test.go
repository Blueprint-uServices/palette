package palette

import (
	"math"
	"testing"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func TestModelNetworkIsTheDrawsMedian(t *testing.T) {
	net := ModelNetwork([]topology.GCMNetworkOverheadInfo{
		{Name: "pooled", Quantiles: []float64{0, 2, 10}},                                  // median at the middle point
		{Name: "levels", Quantiles: []float64{0, 10}, SlowQuantiles: []float64{100, 200}}, // 0.8 * x/10 = 0.5
		{Name: "no slow table", Quantiles: []float64{0, 4}, SlowQuantiles: nil},           // the share does not apply
	}, 0.2)
	for name, want := range map[string]float64{"pooled": 2, "levels": 6.25, "no slow table": 2} {
		if math.Abs(net[name]-want) > 1e-6 {
			t.Errorf("%s: got %v, want %v", name, net[name], want)
		}
	}
}
