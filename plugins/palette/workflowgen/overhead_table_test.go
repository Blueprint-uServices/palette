package workflowgen

import (
	"strings"
	"testing"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func TestOverheadTableWritesTheSlowTable(t *testing.T) {
	args := serviceGCMArgs{Overheads: []topology.GCMNetworkOverheadInfo{
		{Name: "B", Quantiles: []float64{1, 2}, SlowQuantiles: []float64{8, 9}},
		{Name: "C", Quantiles: []float64{3, 4}},
	}}
	got := args.OverheadTable()
	for _, want := range []string{`"B": {1, 2}`, `"B` + slowOverheadSuffix + `": {8, 9}`, `"C": {3, 4}`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	if strings.Contains(got, `"C`+slowOverheadSuffix) {
		t.Errorf("C has no slow table, got\n%s", got)
	}
}
