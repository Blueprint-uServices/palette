package mmul

import (
	"math"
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

// Matrices holds the operands and result of one m x k by k x n multiply, so that repeated multiplies allocate nothing
type Matrices struct {
	a, b, c *mat.Dense
}

func NewMatrices(m int, n int, k int) *Matrices {
	return &Matrices{a: mat.NewDense(m, k, nil), b: mat.NewDense(k, n, nil), c: mat.NewDense(m, n, nil)}
}

// Multiply does MatrixMultiply's work in x's matrices: fresh random operands, their product and its 1-norm
func (x *Matrices) Multiply() float64 {
	for _, d := range [][]float64{x.a.RawMatrix().Data, x.b.RawMatrix().Data} {
		for i := range d {
			d[i] = rand.NormFloat64()
		}
	}
	x.c.Mul(x.a, x.b)
	// the 1-norm (largest column sum of absolute values) by hand: mat's Norm allocates its work space
	c := x.c.RawMatrix()
	norm := 0.0
	for j := 0; j < c.Cols; j++ {
		sum := 0.0
		for i := 0; i < c.Rows; i++ {
			sum += math.Abs(c.Data[i*c.Stride+j])
		}
		norm = max(norm, sum)
	}
	return norm
}
