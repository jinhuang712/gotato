package sandbox

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// Stdout and stderr arrive together in order, and a zero exit adds no line.
func TestBashOutputOrder(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "echo one; echo two >&2; echo three"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := textOf(r); got != "one\ntwo\nthree\n" {
		t.Fatalf("text = %q", got)
	}
	if r.Metadata[contract.MetaExitCode] != "0" {
		t.Fatalf("metadata = %v", r.Metadata)
	}
}

// A non-zero exit is still status ok, with a last line naming the code.
func TestBashExitCode(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "pwd; exit 3"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := textOf(r); got != ws+"\n[exit code 3]" {
		t.Fatalf("text = %q", got)
	}
	if r.Metadata[contract.MetaExitCode] != "3" {
		t.Fatalf("metadata = %v", r.Metadata)
	}
}

// An output of many short lines keeps its first and its last 1,000 lines
// around a line that says which lines it left out, and saves all of it to a
// file. The read that line names returns the lines left out and no other, so
// the three parts together are the whole output.
func TestBashCutsLongOutput(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "seq 1 3000"})
	text := textOf(r)
	note, saved := cutNote(t, text)
	if want := "[Output cut here: lines 1001 to 2000 of 3000, 5000 of 13893 bytes. Read them with read, offset=1001 and limit=1000. All of it: "; !strings.HasPrefix(note, want) {
		t.Fatalf("note = %q, want it to start with %q", note, want)
	}
	if !strings.HasPrefix(text, "1\n2\n") || !strings.Contains(text, "\n1000\n"+note+"\n2001\n") || !strings.HasSuffix(text, "\n3000\n") {
		t.Fatalf("cut wrong:\n%.60s\n...\n%s", text, text[len(text)-60:])
	}
	whole := readFile(t, saved)
	if lines := strings.Count(whole, "\n"); lines != 3000 {
		t.Fatalf("saved file has %d lines", lines)
	}
	first, last, _ := strings.Cut(text, note+"\n")
	left, _, _ := strings.Cut(textOf(call(t, s, contract.ToolRead, contract.ReadArgs{Path: saved, Offset: 1001, Limit: 1000})), "[Lines ")
	if first+left+last != whole {
		t.Fatalf("the start, the %d bytes the read returned and the end are not the whole output", len(left))
	}
}

// An output of wide lines keeps up to 2 KiB of whole lines from its start and from
// its end.
func TestBashCutsWideOutput(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "for i in $(seq 1 1000); do printf '%099d\\n' $i; done"})
	text := textOf(r)
	note, _ := cutNote(t, text)
	first, last, _ := strings.Cut(text, note+"\n")
	for name, part := range map[string]string{"start": first, "end": last} {
		if len(part) != 2000 || !strings.HasSuffix(part, "\n") {
			t.Fatalf("the %s holds %d bytes, want 20 whole lines of 100", name, len(part))
		}
	}
	if !strings.HasPrefix(first, strings.Repeat("0", 98)+"1\n") || !strings.HasSuffix(last, "1000\n") {
		t.Fatal("the cut does not keep the first and the last line")
	}
	if want := "[Output cut here: lines 21 to 980 of 1000, 96000 of 100000 bytes. Read them with read, offset=21 and limit=960. All of it: "; !strings.HasPrefix(note, want) {
		t.Fatalf("note = %q, want it to start with %q", note, want)
	}
	if len(text) > maxOutputBytes+len(note)+1 {
		t.Fatalf("the result holds %d bytes", len(text))
	}
}

// childPID reads the PID a command wrote to path, once it is there.
func childPID(t *testing.T, path string) int {
	t.Helper()
	var pid int
	testkit.Eventually(t, "the child PID", func() bool {
		b, err := os.ReadFile(path)
		if err != nil || !strings.HasSuffix(string(b), "\n") {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil
	})
	return pid
}

// Progress reaches the caller while the command still runs.
func TestBashProgressBeforeEnd(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	var mu sync.Mutex
	var pieces []string
	progress := func(text string) {
		mu.Lock()
		defer mu.Unlock()
		pieces = append(pieces, text)
		if strings.Contains(strings.Join(pieces, ""), "first") {
			_ = os.WriteFile(filepath.Join(ws, "go-on"), nil, 0o644)
		}
	}
	r, err := callWith(t, s, toolCall{id: contract.ToolBash, progress: progress,
		args: contract.BashArgs{Command: "echo first; while [ ! -f go-on ]; do sleep 0.02; done; echo last", Timeout: 20}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(pieces, ""); got != "first\nlast\n" {
		t.Fatalf("progress = %q", got)
	}
}

// Progress pieces are at most 4 KiB each.
func TestBashProgressPieceSize(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	var pieces []string
	progress := func(text string) { pieces = append(pieces, text) }
	_, err := callWith(t, s, toolCall{id: contract.ToolBash, args: contract.BashArgs{Command: "head -c 20000 /dev/zero | tr '\\0' x"}, progress: progress})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, piece := range pieces {
		if len(piece) > progressPieceBytes {
			t.Fatalf("piece of %d bytes", len(piece))
		}
		total += len(piece)
	}
	if total != 20000 {
		t.Fatalf("progress carried %d bytes", total)
	}
}

// A call may ask for any number of seconds, and one far past the bound does not
// wrap round to a command that is stopped at once.
func TestTimeoutOfStaysWithinItsBounds(t *testing.T) {
	t.Parallel()
	for seconds, want := range map[int]time.Duration{
		-1: defaultTimeout, 0: defaultTimeout, 5: 5 * time.Second, 3601: maxTimeout, 10_000_000_000: maxTimeout,
	} {
		if got := timeoutOf(seconds); got != want {
			t.Errorf("timeoutOf(%d) = %v, want %v", seconds, got, want)
		}
	}
}
