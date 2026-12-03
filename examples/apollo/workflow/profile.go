package workflow

import (
	"log"
	"os"
	"runtime/pprof"
	"strconv"
	"time"
)

// PALETTE_CPUPROFILE=<file> writes a CPU profile of the first PALETTE_CPUPROFILE_SECONDS (default 120), and
// PALETTE_ALLOCPROFILE=<file> the allocations by call site up to then.
func init() {
	path, allocPath := os.Getenv("PALETTE_CPUPROFILE"), os.Getenv("PALETTE_ALLOCPROFILE")
	if path == "" && allocPath == "" {
		return
	}
	secs, err := strconv.Atoi(os.Getenv("PALETTE_CPUPROFILE_SECONDS"))
	if err != nil {
		secs = 120
	}
	var f *os.File
	if path != "" {
		if f, err = os.Create(path); err == nil {
			err = pprof.StartCPUProfile(f)
		}
		if err != nil {
			log.Printf("cpu profile: %v", err)
			f = nil
		}
	}
	go func() {
		time.Sleep(time.Duration(secs) * time.Second)
		if f != nil {
			pprof.StopCPUProfile()
			f.Close()
			log.Printf("cpu profile written to %s", path)
		}
		if allocPath != "" {
			a, err := os.Create(allocPath)
			if err == nil {
				err = pprof.Lookup("allocs").WriteTo(a, 0)
				a.Close()
			}
			if err != nil {
				log.Printf("alloc profile: %v", err)
			} else {
				log.Printf("alloc profile written to %s", allocPath)
			}
		}
	}()
}
