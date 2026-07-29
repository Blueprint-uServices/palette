package gcm

import (
	"sync"
	"time"

	"github.com/blueprint-uservices/palette/runtime/mmul"
)

// mmulWorkspaces hands each goroutine its own set of matrices, so concurrent
// requests burn CPU without allocating and without sharing buffers.
var mmulWorkspaces = sync.Pool{
	New: func() any { return mmul.NewWorkspace(4, 4, 4) },
}

func DoWorkMMul(latency float64) {
	if latency < 0 {
		return
	}

	deadline := time.Now().Add(time.Microsecond * time.Duration(int64(latency)))

	w := mmulWorkspaces.Get().(*mmul.Workspace)
	defer mmulWorkspaces.Put(w)

	// A batch of multiplies between clock reads, so time.Now() is not itself
	// the dominant cost for short durations. Checking a deadline rather than
	// selecting on a timer channel also avoids allocating a timer per call.
	for {
		for i := 0; i < 32; i++ {
			w.Multiply()
		}
		if !time.Now().Before(deadline) {
			return
		}
	}
}

func DoWorkSleep(latency float64) {
	time.Sleep(time.Microsecond * time.Duration(int64(latency)))
}
