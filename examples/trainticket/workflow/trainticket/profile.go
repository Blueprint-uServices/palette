package trainticket

import (
	"log"
	"os"
	"os/signal"
	"runtime/pprof"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Copied from palette runtime/gcm/profile.go so the actual services can be profiled like the composite.
// PALETTE_CPUPROFILE=<file> writes a CPU profile and PALETTE_ALLOCPROFILE=<file> the allocations (by call site, since
// the process started), both at PALETTE_CPUPROFILE_SECONDS (default 120) or at SIGTERM, whichever comes first; the
// SIGTERM then goes on as before.
func init() {
	cpuPath, allocPath := os.Getenv("PALETTE_CPUPROFILE"), os.Getenv("PALETTE_ALLOCPROFILE")
	if cpuPath == "" && allocPath == "" {
		return
	}
	secs, err := strconv.Atoi(os.Getenv("PALETTE_CPUPROFILE_SECONDS"))
	if err != nil {
		secs = 120
	}
	var cpu *os.File
	if cpuPath != "" {
		if cpu, err = os.Create(cpuPath); err == nil {
			err = pprof.StartCPUProfile(cpu)
		}
		if err != nil {
			log.Printf("cpu profile: %v", err)
			cpu = nil
		}
	}
	var once sync.Once
	write := func() {
		once.Do(func() {
			if cpu != nil {
				pprof.StopCPUProfile()
				cpu.Close()
				log.Printf("cpu profile written to %s", cpuPath)
			}
			if allocPath != "" {
				f, err := os.Create(allocPath)
				if err == nil {
					err = pprof.Lookup("allocs").WriteTo(f, 0)
					f.Close()
				}
				if err != nil {
					log.Printf("alloc profile: %v", err)
				} else {
					log.Printf("alloc profile written to %s", allocPath)
				}
			}
		})
	}
	go func() {
		time.Sleep(time.Duration(secs) * time.Second)
		write()
	}()
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	go func() {
		<-term
		write()
		signal.Reset(syscall.SIGTERM)
		syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
}
