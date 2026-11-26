package gcm

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestChildren(t *testing.T) {
	b := NewCausalBaggage()
	ctx := SetBaggage(context.Background(), b)
	AddChildren(b, []float64{10, 30, 20}) // a concurrent state: 30
	AddChildren(b, []float64{5})          // a sequential one: 5
	if got := Children(ctx); got != 35 {
		t.Fatalf("children %v, want 35", got)
	}
}

func TestParamAt(t *testing.T) {
	p := &Param{Points: []float64{100, 300, 1000}, Adjust: []float64{-50, -250, -1050}}
	for _, c := range [][2]float64{{0, -50}, {100, -50}, {200, -150}, {300, -250}, {650, -650}, {5000, -1050}} {
		if got := p.At(c[0]); got != c[1] {
			t.Fatalf("At(%v) = %v, want %v", c[0], got, c[1])
		}
	}
	if got := (&Param{}).At(123); got != 0 {
		t.Fatalf("no points: %v", got)
	}
}

func TestLoadParam(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calibration.json")
	if err := os.WriteFile(path, []byte(`{"apis": {"a": {"points": [0, 10], "adjust": [-5, -15]}}}`), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PALETTE_CALIBRATION", path)
	if p := LoadParam("a"); p.At(5) != -10 {
		t.Fatalf("a: %+v", p)
	}
	if p := LoadParam("missing"); p.At(5) != 0 {
		t.Fatalf("missing: %+v", p)
	}
}
