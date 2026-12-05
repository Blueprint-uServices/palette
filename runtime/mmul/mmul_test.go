package mmul

import "testing"

func TestMultiplyAllocatesNothing(t *testing.T) {
	x := NewMatrices(4, 4, 4)
	if n := testing.AllocsPerRun(1000, func() { x.Multiply() }); n != 0 {
		t.Fatalf("Multiply allocated %v times per call", n)
	}
}

func BenchmarkMatrixMultiply(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		MatrixMultiply(4, 4, 4)
	}
}

func BenchmarkMultiply(b *testing.B) {
	b.ReportAllocs()
	x := NewMatrices(4, 4, 4)
	for i := 0; i < b.N; i++ {
		x.Multiply()
	}
}
