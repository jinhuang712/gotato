//go:build unix

package adapter

import (
	"os"
	"runtime"
	"syscall"
)

// kilobyte is the unit Linux reports a peak resident size in; macOS reports
// bytes.
const kilobyte = 1024

// peakRSS is the peak resident memory of an exited process, in bytes, from
// its rusage, or nil when it has none.
func peakRSS(state *os.ProcessState) *int64 {
	if state == nil {
		return nil
	}
	usage, ok := state.SysUsage().(*syscall.Rusage)
	if !ok || usage == nil {
		return nil
	}
	peak := usage.Maxrss
	if runtime.GOOS != "darwin" {
		peak *= kilobyte
	}
	return &peak
}
