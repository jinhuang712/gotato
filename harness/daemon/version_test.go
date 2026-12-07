package daemon

import (
	"runtime"
	"testing"
)

// versionAllocLimit is the most a call of ExecutableVersion may allocate: far
// less than the program's file, which is megabytes.
const versionAllocLimit = 1 << 20

// The version is the hash of the program's file, read through the hash
// rather than held whole.
func TestVersionHashesWithoutHoldingTheFile(t *testing.T) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	v := ExecutableVersion()
	runtime.ReadMemStats(&after)
	if v == "unknown" || len(v) != 2*versionBytes {
		t.Fatalf("the version is %q", v)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got >= versionAllocLimit {
		t.Errorf("ExecutableVersion allocated %d bytes, want less than %d", got, versionAllocLimit)
	}
}
