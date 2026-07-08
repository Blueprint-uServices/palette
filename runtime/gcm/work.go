package gcm

import (
	"time"

	"github.com/blueprint-uservices/palette/runtime/mmul"
)

// DoWorkMMul performs CPU-bound work for the specified latency duration using matrix multiplication.
// It repeatedly multiplies 4x4 matrices until the specified latency (in microseconds) has elapsed.
// This provides more realistic CPU utilization compared to simple sleep-based delays.
// If latency is negative or zero, returns immediately without doing work.
func DoWorkMMul(latency float64) {
	if latency < 0 {
		return
	}
	dur := time.Microsecond * time.Duration(int64(latency))
	// Replace with more meaningful work
	timer := time.NewTimer(dur)
	for {
		select {
		case <-timer.C:
			return
		default:
			mmul.MatrixMultiply(4, 4, 4)
		}
	}
}

// DoWorkSleep performs a simple time-based delay for the specified latency duration.
// This is a lightweight way to simulate execution time without CPU overhead.
// The latency parameter is in microseconds.
// This is simpler than DoWorkMMul but doesn't consume CPU cycles.
func DoWorkSleep(latency float64) {
	time.Sleep(time.Microsecond * time.Duration(int64(latency)))
}
