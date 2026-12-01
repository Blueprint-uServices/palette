package hotelreservation

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// DIAG: the frontend's backend errors by call site and message, printed every 30 s.
var (
	diagMu     sync.Mutex
	diagCounts = map[string]int{}
	diagOnce   sync.Once
)

func diagErr(site string, err error) {
	diagOnce.Do(func() {
		go func() {
			for range time.Tick(30 * time.Second) {
				diagMu.Lock()
				lines := make([]string, 0, len(diagCounts))
				for k, n := range diagCounts {
					lines = append(lines, fmt.Sprintf("%8d  %s", n, k))
				}
				diagCounts = map[string]int{}
				diagMu.Unlock()
				sort.Sort(sort.Reverse(sort.StringSlice(lines)))
				fmt.Printf("DIAG frontend errors, last 30 s (%d kinds):\n", len(lines))
				for _, l := range lines {
					fmt.Println(l)
				}
			}
		}()
	})
	msg := err.Error()
	if len(msg) > 200 {
		msg = msg[:200]
	}
	diagMu.Lock()
	diagCounts[site+": "+msg]++
	diagMu.Unlock()
}
