package gcm

import (
	"context"
	"testing"
)

func TestSampleOverheadInPicksTheLevelsTable(t *testing.T) {
	tables := map[string][]float64{"B": {1, 1}, "B" + slowOverheadSuffix: {9, 9}, "C": {2, 2}}
	level := func(slow float64) context.Context {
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
		{"slow request, slow table", level(1), "B", 9},
		{"fast request", level(0), "B", 1},
		{"slow request, no slow table", level(1), "C", 2},
		{"no baggage", context.Background(), "B", 1},
	} {
		if got := SampleOverheadIn(c.ctx, tables, c.api); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
