package window

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// logLines are the lines from..to of a log, each of eleven bytes.
func logLines(from, to int) string {
	var b strings.Builder
	for i := from; i <= to; i++ {
		fmt.Fprintf(&b, "row %06d\n", i)
	}
	return b.String()
}

// logRig is a reader of a fake Daemon's outputs with no goroutine of its own.
type logRig struct {
	daemon fakeDaemon
	reader *taskReader
	last   logShown
	shows  int
}

func newLogRig() *logRig {
	r := &logRig{}
	r.reader = newTaskReader(r.daemon.TaskOutput, func(_ logKey, now logShown) { r.last = now; r.shows++ })
	return r
}

// pull reads the task "t" now, whatever is due.
func (r *logRig) pull(keep int, full bool) logShown {
	w := logWant{logKey{"t", full}, keep, 0}
	r.reader.logOf(w).due = r.reader.logOf(w).due.Add(-failedEvery)
	r.reader.pull(context.Background(), w)
	return r.last
}

// span is the first and the last line that show, and how many there are.
func span(now logShown) string {
	if len(now.rows) == 0 {
		return "none"
	}
	return fmt.Sprint(now.rows[0].text, " to ", now.rows[len(now.rows)-1].text, ", ", len(now.rows))
}

// A folded task reads the last bytes, an open one 256 KiB, and the full log
// 1 MiB, and each then reads only what is new.
func TestReadersReachBack(t *testing.T) {
	r := newLogRig()
	r.daemon.logs.set("t", logLines(1, 200_000), false)
	for _, c := range []struct {
		keep int
		full bool
	}{{logPeek, false}, {logKeep, false}, {logFull, true}} {
		now := r.pull(c.keep, c.full)
		lines := c.keep / 11
		if want := fmt.Sprintf("row %06d to row 200000, %d", 200_001-lines, lines); !now.cut || span(now) != want {
			t.Errorf("keep %d: %s, cut %v, want %s", c.keep, span(now), now.cut, want)
		}
	}
	shows, reads := r.shows, r.daemon.logs.reads("t")
	r.pull(logFull, true)
	if r.shows != shows || r.daemon.logs.reads("t") != reads+1 {
		t.Errorf("an output with nothing new was shown %d times over %d reads", r.shows-shows, r.daemon.logs.reads("t")-reads)
	}
	r.daemon.logs.add("t", "the end")
	if now := r.pull(logFull, true); now.latest != "the end" {
		t.Errorf("the latest line is %q", now.latest)
	}
}

// A task that writes faster than it is read goes on at its end.
func TestAReaderSkipsWhatItCannotKeepUpWith(t *testing.T) {
	r := newLogRig()
	r.daemon.logs.set("t", "first\n", false)
	before := r.pull(logPeek, false)
	r.daemon.logs.add("t", logLines(1, 90_000))
	now := r.pull(logPeek, false)
	if now.latest != "row 090000" || !now.cut || now.rows[0].no <= before.rows[0].no {
		t.Errorf("shows %s, cut %v, from line %d", span(now), now.cut, now.rows[0].no)
	}
}

// A task that ended is read to its end and then no more, and one that fails is
// read again.
func TestAReaderStopsAndTriesAgain(t *testing.T) {
	r := newLogRig()
	r.daemon.logs.set("t", "all\n", true)
	r.daemon.logs.fail("t", errors.New("no connection"))
	if now := r.pull(logPeek, false); now.read || now.problem.words() != "Could not read the output. Trying again." {
		t.Errorf("after a failed read: %+v", now)
	}
	r.daemon.logs.fail("t", &client.Error{Code: contract.CodeOutputGone})
	if now := r.pull(logPeek, false); now.problem.words() != "The output was removed" {
		t.Errorf("after the output was removed: %+v", now)
	}
	r.daemon.logs.fail("t", nil)
	if now := r.pull(logPeek, false); now.problem != readWell || now.latest != "all" {
		t.Errorf("after a read that went well: %+v", now)
	}
	reads := r.daemon.logs.reads("t")
	r.pull(logPeek, false)
	if n := r.daemon.logs.reads("t") - reads; n != 0 {
		t.Errorf("an ended task was read %d times more", n)
	}
	// What a full log read is let go with it.
	r.pull(logFull, true)
	r.reader.forget(nil)
	if _, kept := r.reader.logs[logKey{"t", true}]; kept || len(r.reader.logs) != 1 {
		t.Errorf("the reader keeps %d logs", len(r.reader.logs))
	}
}

// follow replaces what is wanted and wakes the reader once.
func TestFollowWakesTheReader(t *testing.T) {
	r := newLogRig()
	r.reader.follow(nil)
	r.reader.follow([]logWant{{key: logKey{id: "t"}}})
	if len(r.reader.wake) != 1 || !slices.Equal(r.reader.wants, []logWant{{key: logKey{id: "t"}}}) {
		t.Errorf("wants %+v, woken %d times", r.reader.wants, len(r.reader.wake))
	}
}

// A full log whose task the Daemon no longer lists gives way to the list, which
// reads its outputs, and there is no log left for Escape to close.
func TestAFullLogWhoseTaskIsGone(t *testing.T) {
	p := newPageView(t, pageTasks[0])
	p.clicks("Run all tests, running")
	p.clicks("Full log")
	p.tasks = nil
	p.daemon.logs.set("build", pageOutputs["build"], true)
	p.tasks = append(p.tasks, pageTasks[3])
	p.lists()
	p.waits("438 modules transformed")
	p.tt.Key(0, ui.KeyEscape)
	settle(p.tt)
	p.wantPane("after one Escape", paneBody)
}
