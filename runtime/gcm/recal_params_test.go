package gcm

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestLocalExecCorrectionAt(t *testing.T) {
	c := &LocalExecCorrection{LocalExecs: []float64{100, 300, 1000}, Corrections: []float64{-50, -250, -1050}}
	for _, x := range [][2]float64{{0, -50}, {100, -50}, {200, -150}, {300, -250}, {650, -650}, {5000, -1050}} {
		if got := c.At(x[0]); got != x[1] {
			t.Fatalf("At(%v) = %v, want %v", x[0], got, x[1])
		}
	}
	if got := (&LocalExecCorrection{}).At(123); got != 0 {
		t.Fatalf("no table: %v", got)
	}
}

func TestLoadLocalExecCorrection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recal_params.json")
	if err := os.WriteFile(path, []byte(`{"local_exec": {"a": {"local_execs": [0, 10], "corrections": [-5, -15]}}}`), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PALETTE_RECAL_PARAMS", path)
	recalParams.once = sync.Once{} // read the file again, whichever test read it first
	defer func() { recalParams.once, recalParams.localExec = sync.Once{}, nil }()
	if c := LoadLocalExecCorrection("a"); c.At(5) != -10 {
		t.Fatalf("a: %+v", c)
	}
	if c := LoadLocalExecCorrection("missing"); c.At(5) != 0 {
		t.Fatalf("missing: %+v", c)
	}
}
