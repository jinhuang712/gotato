package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// loadLimit is how long reading the machine's load may take.
const loadLimit = 2 * time.Second

// machineRoom reports whether this machine can take one more trial beside
// running ones: a core for each trial, and a load under its cores, so that a
// trial waits while other work keeps the machine busy.
func machineRoom(running int) bool {
	cores := runtime.NumCPU()
	return running < cores && loadAverage() < float64(cores)
}

// loadAverage is the machine's load over the last minute, from /proc on
// Linux and from sysctl on macOS.
func loadAverage() float64 {
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		return firstNumber(string(raw))
	}
	ctx, cancel := context.WithTimeout(context.Background(), loadLimit)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "sysctl", "-n", "vm.loadavg").Output()
	// [LIMITATION] a machine that reports no load is bounded by its cores alone.
	if err != nil {
		return 0
	}
	return firstNumber(strings.Trim(strings.TrimSpace(string(raw)), "{}"))
}

// firstNumber is the first field of text as a number, or 0 when it is none.
func firstNumber(text string) float64 {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return 0
	}
	n, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return n
}
