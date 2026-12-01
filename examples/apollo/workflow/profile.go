package workflow

import (
	"log"
	"os"
	"runtime/pprof"
	"strconv"
	"time"
)

// PALETTE_CPUPROFILE=<file> writes a CPU profile of the first PALETTE_CPUPROFILE_SECONDS (default 120).
func init() {
	path := os.Getenv("PALETTE_CPUPROFILE")
	if path == "" {
		return
	}
	secs, err := strconv.Atoi(os.Getenv("PALETTE_CPUPROFILE_SECONDS"))
	if err != nil {
		secs = 120
	}
	f, err := os.Create(path)
	if err != nil {
		log.Printf("cpu profile: %v", err)
		return
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		log.Printf("cpu profile: %v", err)
		return
	}
	go func() {
		time.Sleep(time.Duration(secs) * time.Second)
		pprof.StopCPUProfile()
		f.Close()
		log.Printf("cpu profile written to %s", path)
	}()
}
