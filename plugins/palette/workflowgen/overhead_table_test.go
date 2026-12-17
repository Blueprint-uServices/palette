package workflowgen

import (
	"strings"
	"testing"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func TestOverheadTables(t *testing.T) {
	args := serviceGCMArgs{Overheads: []topology.GCMNetworkOverheadInfo{
		{Name: "B", Quantiles: []float64{1, 2}, SlowQuantiles: []float64{8, 9}},
		{Name: "C", Quantiles: []float64{3, 4}},
	}}
	tables, slow := args.OverheadTable(), args.SlowOverheadTable()
	for _, want := range []string{`"B": {1, 2}`, `"C": {3, 4}`} {
		if !strings.Contains(tables, want) {
			t.Errorf("missing %s in\n%s", want, tables)
		}
	}
	if !strings.Contains(slow, `"B": {8, 9}`) || strings.Contains(slow, `"C"`) {
		t.Errorf("want only B's slow table, got\n%s", slow)
	}
}
