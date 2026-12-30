package daemon

import (
	"io"
	"runtime"
	"strings"
	"testing"
)

// versionAllocLimit is the most a call of ExecutableVersion may allocate: far
// less than the program's file, which is megabytes.
const versionAllocLimit = 1 << 20

// The program's version is named without holding its file.
func TestVersionIsNamedWithoutHoldingTheFile(t *testing.T) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	v := ExecutableVersion()
	runtime.ReadMemStats(&after)
	if v == unknownVersion || len(v) != 2*versionBytes {
		t.Fatalf("the version is %q", v)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got >= versionAllocLimit {
		t.Errorf("ExecutableVersion allocated %d bytes, want less than %d", got, versionAllocLimit)
	}
}

// program is the file of a program of size bytes with the build ID given in
// front of its code, or none, and with end as its last bytes.
func program(id string, size int, end string) string {
	head := strings.Repeat("h", 4096)
	if id != "" {
		head += buildIDStart + id + buildIDEnd
	}
	return head + strings.Repeat("c", size-len(head)-len(end)) + end
}

// Two builds have two names, whether or not the file has a build ID, and a
// file with one is read no further than the ID may stand.
func TestVersionTellsBuildsApart(t *testing.T) {
	const size = 4 * buildIDWithin
	versions := map[string]string{}
	for name, file := range map[string]string{
		"a build ID":                  program("one", size, "end"),
		"another build ID":            program("two", size, "end"),
		"no build ID":                 program("", size, "end"),
		"no build ID, another end":    program("", size, "END"),
		"an empty build ID":           strings.Replace(program("x", size, "end"), buildIDStart+"x", buildIDStart, 1),
		"a file shorter than a head":  program("", buildIDWithin/2, "end"),
		"a build ID with no end mark": strings.Replace(program("one", size, "end"), buildIDEnd, "", 1),
	} {
		v := versionOf(strings.NewReader(file))
		if other, taken := versions[v]; taken || v == unknownVersion {
			t.Errorf("%s: the version is %q, as of %q", name, v, other)
		}
		versions[v] = name
	}

	file := strings.NewReader(program("one", size, "end"))
	versionOf(file)
	if read := size - file.Len(); read != buildIDWithin {
		t.Errorf("%d bytes of a file with a build ID were read, want %d", read, buildIDWithin)
	}
	if v := versionOf(strings.NewReader("")); v != unknownVersion {
		t.Errorf("the version of an empty file is %q", v)
	}
	if v := versionOf(io.MultiReader(strings.NewReader(program("", size, "")), broken{})); v != unknownVersion {
		t.Errorf("the version of a file that cannot be read to its end is %q", v)
	}
}

// broken is a file that fails to be read.
type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, io.ErrClosedPipe }
