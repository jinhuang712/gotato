//go:build !unix

package adapter

import "os"

// peakRSS is nil where the process's rusage is not read.
func peakRSS(*os.ProcessState) *int64 { return nil }
