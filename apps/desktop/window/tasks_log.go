package window

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// logPeek is how much of the end of a folded task's output is read, for its
	// latest message, logKeep how much an open one keeps, and logFull how much
	// the full log shows, in bytes.
	logPeek = 8 << 10
	logKeep = contract.MaxTaskOutputBytes
	logFull = 1 << 20

	// openEvery and foldedEvery are the time between two reads of a task, and
	// failedEvery that after a read that failed.
	openEvery   = 500 * time.Millisecond
	foldedEvery = time.Second
	failedEvery = 2 * time.Second

	// logPasses is the most reads of one task in a row.
	// [LIVENESS] a task that writes as fast as it is read keeps no other from its turn.
	logPasses = 8
)

// logKey names an output that is shown: that of a task in the list, or its
// full log, which reaches further back.
type logKey struct {
	id   string
	full bool
}

// logWant is an output to follow, keep bytes of its end, read once in every.
type logWant struct {
	key   logKey
	keep  int
	every time.Duration
}

// logShown is an output as the page shows it.
type logShown struct {
	rows []outputRow
	// latest is the last line that is not blank, and columns the widest line.
	latest  string
	columns int
	// read says a read succeeded, cut that earlier output is left out, and
	// problem what the last read met.
	read, cut bool
	problem   readProblem
}

// readProblem is why an output could not be read.
type readProblem int

const (
	readWell readProblem = iota
	// readGone is an output that was removed, readElsewhere one the Daemon
	// cannot reach, and readFailed any other failure, after which it is read
	// again.
	readGone
	readElsewhere
	readFailed
)

// words says the problem, and nothing after a read that went well.
func (p readProblem) words() string {
	switch p {
	case readGone:
		return "The output was removed"
	case readElsewhere:
		return "The output is not available here"
	case readFailed:
		return "Could not read the output. Trying again."
	}
	return ""
}

// taskLog is an output as it was read so far.
type taskLog struct {
	plainOutput

	// at is the offset the next read starts at, counted back from the end while
	// it is negative.
	at int64
	// due is when the next read is, and done says the task ended and all it
	// wrote was read.
	due     time.Time
	read    bool
	done    bool
	problem readProblem
}

// restart has the next read begin at the end of the output again.
func (l *taskLog) restart() {
	l.plainOutput.restart()
	l.at, l.due, l.done = -int64(l.keep), time.Time{}, false
}

// take adds what a read answered, and reports whether there is more to read at
// once.
func (l *taskLog) take(out contract.TaskOutput) bool {
	if l.at < 0 && out.From > 0 {
		l.cut, l.ragged = true, true
	}
	l.write(out.Text)
	moved := out.Next > l.at
	l.at = out.Next
	left := out.Size - out.Next
	l.done = !out.Running && left <= 0
	if left > int64(l.keep) {
		// The task writes faster than the page reads, so the page goes on at the end.
		l.restart()
		return true
	}
	return left > 0 && moved
}

// shown is the output as the page shows it.
func (l *taskLog) shown() logShown {
	out := logShown{rows: l.plainOutput.shown(), read: l.read, cut: l.cut, problem: l.problem}
	out.latest = latestLine(out.rows)
	for _, row := range out.rows {
		out.columns = max(out.columns, row.columns)
	}
	return out
}

// taskReader reads the outputs that a page shows, all in the one goroutine that
// calls run.
type taskReader struct {
	read func(ctx context.Context, id string, from int64, limit int) (contract.TaskOutput, error)
	// show is told of each output that changed.
	show func(key logKey, now logShown)
	// wake has run look at what is wanted before the next read is due.
	wake chan struct{}
	logs map[logKey]*taskLog

	mu    sync.Mutex
	wants []logWant
}

// newTaskReader returns a reader of the outputs that read answers.
func newTaskReader(read func(context.Context, string, int64, int) (contract.TaskOutput, error), show func(logKey, logShown)) *taskReader {
	return &taskReader{read: read, show: show, wake: make(chan struct{}, 1), logs: map[logKey]*taskLog{}}
}

// follow says which outputs to read from now on.
func (r *taskReader) follow(wants []logWant) {
	r.mu.Lock()
	r.wants = wants
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// run reads what is wanted until ctx ends.
func (r *taskReader) run(ctx context.Context) {
	tick := time.NewTicker(openEvery)
	defer tick.Stop()
	for {
		r.mu.Lock()
		wants := r.wants
		r.mu.Unlock()
		r.forget(wants)
		for _, w := range wants {
			r.pull(ctx, w)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-r.wake:
		}
	}
}

// forget drops the full logs that nothing shows.
func (r *taskReader) forget(wants []logWant) {
	for key := range r.logs {
		if key.full && !slices.ContainsFunc(wants, func(w logWant) bool { return w.key == key }) {
			delete(r.logs, key)
		}
	}
}

// logOf is the log of what is wanted, which reaches back as far as is asked.
func (r *taskReader) logOf(w logWant) *taskLog {
	l := r.logs[w.key]
	if l == nil {
		l = &taskLog{}
		l.keep = w.keep
		l.restart()
		r.logs[w.key] = l
	}
	if l.keep < w.keep {
		l.keep = w.keep
		if l.cut {
			l.restart()
		}
	}
	return l
}

// pull reads what an output has more, once it is due.
func (r *taskReader) pull(ctx context.Context, w logWant) {
	l := r.logOf(w)
	now := time.Now()
	// A tick that comes a little early is still the one the read is due at.
	if l.done || now.Add(openEvery/2).Before(l.due) {
		return
	}
	l.due = now.Add(w.every)
	at, was, first := l.at, l.problem, !l.read
	r.catchUp(ctx, w.key.id, l)
	if ctx.Err() == nil && (l.at != at || l.problem != was || first && l.read) {
		r.show(w.key, l.shown())
	}
}

// catchUp reads an output to where it ends now.
func (r *taskReader) catchUp(ctx context.Context, id string, l *taskLog) {
	for range logPasses {
		out, err := r.read(ctx, id, l.at, 0)
		l.problem = readProblemOf(err)
		if err != nil {
			l.due = time.Now().Add(failedEvery)
			return
		}
		l.read = true
		if !l.take(out) {
			return
		}
	}
}

// readProblemOf is the problem that a read met.
func readProblemOf(err error) readProblem {
	switch {
	case err == nil:
		return readWell
	case client.IsCode(err, contract.CodeOutputGone):
		return readGone
	case client.IsCode(err, contract.CodeOutputUnavailable):
		return readElsewhere
	default:
		return readFailed
	}
}
