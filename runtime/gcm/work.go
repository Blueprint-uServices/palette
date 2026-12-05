package gcm

import (
	"sync"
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

// matrices are reused across calls, so DoWorkMMulNoAlloc's steps allocate nothing
var matrices = sync.Pool{New: func() any { return mmul.NewMatrices(4, 4, 4) }}

// DoWorkMMulNoAlloc is DoWorkMMul with the multiplies done in reused matrices
func DoWorkMMulNoAlloc(latency float64) {
	if latency < 0 {
		return
	}
	x := matrices.Get().(*mmul.Matrices)
	defer matrices.Put(x)
	timer := time.NewTimer(time.Microsecond * time.Duration(int64(latency)))
	for {
		select {
		case <-timer.C:
			return
		default:
			x.Multiply()
		}
	}
}

func DoWorkSleep(latency float64) {
	time.Sleep(time.Microsecond * time.Duration(int64(latency)))
}
