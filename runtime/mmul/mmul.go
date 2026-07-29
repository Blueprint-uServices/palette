package mmul

import (
	"math/rand"

	"gonum.org/v1/gonum/mat"
)

func MatrixMultiply(m int, n int, k int) float64 {

	a_data := make([]float64, m*k)
	b_data := make([]float64, k*n)

	for i := range a_data {
		a_data[i] = rand.NormFloat64()
	}
	for i := range b_data {
		b_data[i] = rand.NormFloat64()
	}

	A := mat.NewDense(m, k, a_data)
	B := mat.NewDense(k, n, b_data)

	var C mat.Dense
	C.Mul(A, B)

	return C.Norm(1.0)
}

// Workspace holds pre-allocated matrices so repeated multiplies do not
// allocate.
//
// MatrixMultiply allocates its operands, its result and two mat.Dense headers
// on every call. Used the way work generation uses it - called in a tight loop
// until a deadline - that reaches millions of allocations and hundreds of
// megabytes per second, so the garbage collector runs constantly and its pauses
// land inside the latency being simulated. Reusing a Workspace keeps the same
// arithmetic and memory traffic with no allocation in the loop.
type Workspace struct {
	m, n, k int
	a, b, c []float64
	sink    float64
}

// NewWorkspace allocates the buffers for repeated m*k by k*n multiplies and
// fills the operands once.
func NewWorkspace(m, n, k int) *Workspace {
	w := &Workspace{
		m: m, n: n, k: k,
		a: make([]float64, m*k),
		b: make([]float64, k*n),
		c: make([]float64, m*n),
	}
	for i := range w.a {
		w.a[i] = rand.NormFloat64()
	}
	for i := range w.b {
		w.b[i] = rand.NormFloat64()
	}
	return w
}

// Multiply performs one m*k by k*n multiply into the workspace's result buffer.
// It allocates nothing.
func (w *Workspace) Multiply() {
	for i := 0; i < w.m; i++ {
		for j := 0; j < w.n; j++ {
			sum := 0.0
			for p := 0; p < w.k; p++ {
				sum += w.a[i*w.k+p] * w.b[p*w.n+j]
			}
			w.c[i*w.n+j] = sum
		}
	}
	// Keep the result observable so the compiler cannot drop the loop above.
	w.sink = w.c[0]
}

// Result returns the last computed value, keeping Multiply's output live.
func (w *Workspace) Result() float64 {
	return w.sink
}
