package gcm

import (
	"context"
	"testing"
)

func TestStateCostCorrectionAt(t *testing.T) {
	g := &StateCostCorrection{Real: []float64{100, 110, 150}, Model: []float64{100, 102, 140}}
	for _, c := range [][2]float64{{90, 100}, {100, 100}, {105, 101}, {118, 109.6}, {150, 140}, {300, 140}} {
		if got := g.At(c[0]); got < c[1]-1e-9 || got > c[1]+1e-9 {
			t.Errorf("At(%v) = %v, want %v", c[0], got, c[1])
		}
	}
}

func TestApplyStateCostCorrectionWithoutCorrection(t *testing.T) {
	b := NewCausalBaggage()
	ctx := SetBaggage(context.Background(), b)
	ApplyStateCostCorrection(ctx, b, "NoSuchAPI", "start", 120, 101)
	if got := StateCostCorrectionTotal(ctx); got != 0 {
		t.Fatalf("correction %v without a learned one, want 0", got)
	}
}

func TestApplyStateCostCorrectionSlowClass(t *testing.T) {
	loadRecalParams()
	recalParams.stateCost = map[string]*StateCostCorrection{
		"A|s":      {Real: []float64{100, 200}, Model: []float64{100, 100}},
		"A|s|slow": {Real: []float64{100, 200}, Model: []float64{150, 250}},
	}
	defer func() { recalParams.stateCost = nil }()
	for _, c := range []struct {
		slow float64
		want float64
	}{{0, -50}, {1, 50}} {
		b := NewCausalBaggage()
		b.Set(slowKey, c.slow)
		ctx := SetBaggage(context.Background(), b)
		ApplyStateCostCorrection(ctx, b, "A", "s", 150, 0)
		if got := StateCostCorrectionTotal(ctx); got != c.want {
			t.Errorf("slow %v, correction %v, want %v", c.slow, got, c.want)
		}
	}
}

func TestModelStateCosts(t *testing.T) {
	b := NewCausalBaggage()
	ctx := SetBaggage(context.Background(), b)
	AddModelStateCost(b, 34) // a concurrent state's cost: its longest call and some stagger
	AddModelStateCost(b, 5)  // a one-call state's
	if got := ModelStateCosts(ctx); got != 39 {
		t.Fatalf("total %v, want 39", got)
	}
}
