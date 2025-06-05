package gcm

import (
	"time"

	"github.com/blueprint-uservices/palette/runtime/mmul"
)

func DoWork(latency float64) {
	if latency < 0 {
		return
	}
	dur := time.Microsecond * time.Duration(int64(latency))
	// Replace with more meaningful work
	timer := time.NewTimer(dur)
	for {
		// Keep doing work until the timer fires
		select {
		case <-timer.C:
			return
		default:
			mmul.MatrixMultiply(32, 32, 32)
		}
	}

}
