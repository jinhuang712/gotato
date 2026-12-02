package sandbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Stdout and stderr arrive together in order, and a zero exit adds no line.
func TestBashOutputOrder(t *testing.T) {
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

// An output of wide lines keeps 8 KiB of whole lines from its start and from
// its end.
func TestBashCutsWideOutput(t *testing.T) {
	s, _ := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "for i in $(seq 1 1000); do printf '%099d\\n' $i; done"})
	text := textOf(r)
	note, _ := cutNote(t, text)
	first, last, _ := strings.Cut(text, note+"\n")
	for name, part := range map[string]string{"start": first, "end": last} {
		if len(part) != 8100 || !strings.HasSuffix(part, "\n") {
			t.Fatalf("the %s holds %d bytes, want 81 whole lines of 100", name, len(part))
		}
	}
	if !strings.HasPrefix(first, strings.Repeat("0", 98)+"1\n") || !strings.HasSuffix(last, "1000\n") {
		t.Fatalf("the cut does not keep the first and the last line")
	}
	if want := "[Output cut here: lines 82 to 919 of 1000, 83800 of 100000 bytes. Read them with read, offset=82 and limit=838. All of it: "; !strings.HasPrefix(note, want) {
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
	poll(t, "the child PID", func() bool {
		b, err := os.ReadFile(path)
		if err != nil || !strings.HasSuffix(string(b), "\n") {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil
	})
	return pid
}

// waitGone waits until no process has pid.
func waitGone(t *testing.T, pid int) {
	t.Helper()
	poll(t, "the child to end", func() bool {
		return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
	})
}

// A timeout stops the whole group, a child process too, and keeps the output.
func TestBashTimeoutKillsChild(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "echo started; sleep 60 & echo $! > child.pid; wait", Timeout: 1})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "Timed out after 1 s.", "started")
	waitGone(t, childPID(t, filepath.Join(ws, "child.pid")))
}

// A canceled context stops the group and the call returns the context error.
func TestBashCancelKillsGroup(t *testing.T) {
	s, ws := newTestSandbox(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pidFile := filepath.Join(ws, "child.pid")
	go func() {
		childPID(t, pidFile)
		cancel()
	}()
	_, err := callWith(t, s, toolCall{ctx: ctx, id: contract.ToolBash, args: contract.BashArgs{Command: "sleep 60 & echo $! > child.pid; wait"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	waitGone(t, childPID(t, pidFile))
}

// Progress reaches the caller while the command still runs.
func TestBashProgressBeforeEnd(t *testing.T) {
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
