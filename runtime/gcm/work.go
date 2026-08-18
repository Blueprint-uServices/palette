package gcm

import (
	"runtime"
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

// timerSlack is the point below which the runtime timer stops being usable and
// the deadline has to be tracked by hand. It is set above the ~2ms granularity
// measured inside a container so that a halved sleep still lands short of the
// deadline rather than past it.
const timerSlack = 4 * time.Millisecond

// DoWorkSleep blocks for latency microseconds.
//
// time.Sleep on its own is not accurate enough here. Inside the containers these
// systems run in, the timer granularity is about 2ms, so any shorter sleep
// returns late: measured with 64 concurrent goroutines, targets of 100us, 200us,
// 500us and 1ms all came back at roughly 2000us. Most modelled service times are
// smaller than that, so this is not a small bias but a floor that replaces the
// value being modelled. A time.Ticker behaves identically, since it is driven by
// the same runtime timer.
//
// The delay is therefore served in two parts. While more than timerSlack
// remains, half of it is slept away - parking for half of what is left keeps the
// timer's overshoot a fraction of the remainder, so it cannot run past the
// deadline. The rest is spent yielding, which tracks the deadline closely at the
// cost of occupying a processor; yielding rather than spinning keeps the other
// goroutines on that processor runnable.
//
// Accuracy below the timer granularity is paid for in CPU: measured at 64
// concurrent sleepers, roughly 0.2 cores for a 50ms delay, 1 core for 5ms, and
// no better than a busy loop under 4ms. Nothing can be both accurate and idle
// below the granularity - the choice is which of the two to give up.
func DoWorkSleep(latency float64) {
	if latency < 0 {
		return
	}
	deadline := time.Now().Add(time.Microsecond * time.Duration(int64(latency)))
	for {
		remaining := time.Until(deadline)
		if remaining < timerSlack {
			break
		}
		time.Sleep(remaining / 2)
	}
	for time.Now().Before(deadline) {
		runtime.Gosched()
	}
}
