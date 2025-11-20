package workflow

import (
	"time"
)

func matmul(m int, n int, k int, service string) float64 {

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

	var sleep_times map[string]int
	sleep_times = make(map[string]int)
	sleep_times["a"] = 200
	sleep_times["b"] = 100
	sleep_times["c"] = 50
	sleep_times["d"] = 25

	time.Sleep(time.Duration(sleep_times[service]) * time.Millisecond)

	return 0
}
