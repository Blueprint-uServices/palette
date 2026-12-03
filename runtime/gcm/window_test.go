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

func TestWindowLiveAxis(t *testing.T) {
	g := &Window{Composite: []float64{100, 110, 150}, Model: []float64{100, 102, 140}}
	for i := 0; i < windowRing-1; i++ {
		g.observe(200 + float64(i%101)) // a heavier network than the starting axis's
	}
	if g.Composite[0] != 100 {
		t.Fatalf("axis %v changed before the ring filled", g.Composite)
	}
	g.observe(250)
	if g.Composite[0] != 200 || g.Composite[2] != 300 {
		t.Fatalf("live axis %v, want 200 .. 300", g.Composite)
	}
	if got := g.At(250); got < 101.5 || got > 102.5 { // the live median maps onto the model's
		t.Fatalf("At(250) = %v on the live axis, want ~102", got)
	}
}

func TestCorrectWindowSlowLevel(t *testing.T) {
	loadCalibration()
	params.windows = map[string]*Window{
		"A|s":      {Composite: []float64{100, 200}, Model: []float64{100, 100}},
		"A|s|slow": {Composite: []float64{100, 200}, Model: []float64{150, 250}},
	}
	defer func() { params.windows = nil }()
	for _, c := range []struct {
		slow float64
		want float64
	}{{0, -50}, {1, 50}} {
		b := NewCausalBaggage()
		b.Set(slowKey, c.slow)
		ctx := SetBaggage(context.Background(), b)
		CorrectWindow(ctx, b, "A", "s", 150, 0)
		if got := WindowAdjust(ctx); got != c.want {
			t.Errorf("slow %v: adjust %v, want %v", c.slow, got, c.want)
		}
	}
}
