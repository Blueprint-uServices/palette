package gcm

import (
	"context"
	"testing"
)

func TestWindowAt(t *testing.T) {
	g := &Window{Composite: []float64{100, 110, 150}, Model: []float64{100, 102, 140}}
	for _, c := range [][2]float64{{90, 100}, {100, 100}, {105, 101}, {118, 109.6}, {150, 140}, {300, 140}} {
		if got := g.At(c[0]); got < c[1]-1e-9 || got > c[1]+1e-9 {
			t.Errorf("At(%v) = %v, want %v", c[0], got, c[1])
		}
	}
}

func TestCorrectWindowWithoutMapping(t *testing.T) {
	b := NewCausalBaggage()
	ctx := SetBaggage(context.Background(), b)
	CorrectWindow(ctx, b, "NoSuchAPI", "start", 120, 101)
	if got := WindowAdjust(ctx); got != 0 {
		t.Fatalf("adjust %v without a learned mapping, want 0", got)
	}
}
