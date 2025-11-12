package gcm

import (
	"time"

	"github.com/blueprint-uservices/palette/runtime/mmul"
)

func DoWorkMMul(latency float64) {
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
			mmul.MatrixMultiply(4, 4, 4)
		}
	}

}

func DoWorkSleep(latency float64) {
	println(latency)
	println("slept")
	time.Sleep(time.Microsecond * time.Duration(int64(latency)))
	println("done")

}
