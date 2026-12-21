package gcm

import (
	"context"
	"testing"
)

func TestSampleOverheadInPicksTheClassTable(t *testing.T) {
	tables := map[string][]float64{"B": {1, 1}, "C": {2, 2}}
	slowTables := map[string][]float64{"B": {9, 9}}
	class := func(slow float64) context.Context {
		b := NewCausalBaggage()
		b.Set(slowKey, slow)
		return SetBaggage(context.Background(), b)
	}
	for _, c := range []struct {
		name string
		ctx  context.Context
		api  string
		want float64
	}{
		{"slow request, slow table", class(1), "B", 9},
		{"fast request", class(0), "B", 1},
		{"slow request, no slow table", class(1), "C", 2},
		{"no baggage", context.Background(), "B", 1},
	} {
		if got := SampleOverheadIn(c.ctx, tables, slowTables, c.api); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
