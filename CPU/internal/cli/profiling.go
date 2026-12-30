package cli

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/pprof"
)

func startProfiling(cfg AppConfig, errW io.Writer) func() {
	if errW == nil {
		errW = io.Discard
	}
	var (
		cpuFile  *os.File
		closeCPU func() error
	)

	if path := cfg.CPUProfile; path != "" {
		f, closeFn, err := createScopedFile(path)
		if err != nil {
			_, _ = fmt.Fprintf(errW, "cannot create CPU profile %s: %v\n", path, err)
		} else if startErr := pprof.StartCPUProfile(f); startErr != nil {
			_, _ = fmt.Fprintf(errW, "cannot start CPU profile: %v\n", startErr)
			if cErr := closeFn(); cErr != nil {
				_, _ = fmt.Fprintf(errW, "cannot close profile %s: %v\n", path, cErr)
			}
		} else {
			cpuFile = f
			closeCPU = closeFn
		}
	}

	return func() {
		if cpuFile != nil {
			pprof.StopCPUProfile()
			if cErr := closeCPU(); cErr != nil {
				_, _ = fmt.Fprintf(errW, "cannot close profile %s: %v\n", cfg.CPUProfile, cErr)
			}
		}
		writeMemProfile(cfg.MemProfile, errW)
	}
}

func writeMemProfile(path string, errW io.Writer) {
	if path == "" {
		return
	}
	f, closeFn, err := createScopedFile(path)
	if err != nil {
		_, _ = fmt.Fprintf(errW, "cannot create memory profile %s: %v\n", path, err)
		return
	}
	defer func() {
		if cErr := closeFn(); cErr != nil {
			_, _ = fmt.Fprintf(errW, "cannot close profile %s: %v\n", path, cErr)
		}
	}()

	runtime.GC()
	if err := pprof.WriteHeapProfile(f); err != nil {
		_, _ = fmt.Fprintf(errW, "cannot write memory profile: %v\n", err)
	}
}
