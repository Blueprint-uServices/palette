package workflow

import (
	"time"
)

func matmul(m int, n int, k int) float64 {

	//a_data := make([]float64, m*k)
	//b_data := make([]float64, k*n)
	//
	//for i := range a_data {
	//	a_data[i] = rand.NormFloat64()
	//}
	//for i := range b_data {
	//	b_data[i] = rand.NormFloat64()
	//}
	//
	//A := mat.NewDense(m, k, a_data)
	//B := mat.NewDense(k, n, b_data)
	//
	//var C mat.Dense
	//C.Mul(A, B)
	//
	//return C.Norm(1.0)

	time.Sleep(time.Duration(m) * time.Millisecond)

	return 0
}
