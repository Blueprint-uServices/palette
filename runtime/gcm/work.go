package gcm

import "time"

func DoWork(latency float64) {
	if latency < 0 {
		return
	}
	dur := time.Microsecond * time.Duration(int64(latency))
	// Replace with more meaningful work
	time.Sleep(dur)
}
