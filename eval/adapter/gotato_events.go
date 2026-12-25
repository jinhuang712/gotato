package adapter

import (
	"bytes"
	"io"
	"time"

	"github.com/jinhuang712/gotato/core"
)

// eventLog takes the Events a gotato process prints, one JSON line each, while
// it prints them. It keeps the lines in file as they came, and stops clock for
// as long as the provider has the agent wait.
type eventLog struct {
	file   io.Writer
	clock  *agentClock
	events []core.Event
	// line is what was printed of the line that has not ended. A process that
	// was stopped may leave one, and the Events before it still count.
	line []byte
}

// Write implements io.Writer.
func (l *eventLog) Write(printed []byte) (int, error) {
	for rest, ended := printed, true; ended; {
		var line []byte
		line, rest, ended = bytes.Cut(rest, []byte("\n"))
		l.line = append(l.line, line...)
		if ended {
			l.read(l.line)
			l.line = l.line[:0]
		}
	}
	return l.file.Write(printed)
}

// read takes a whole line, which is skipped when it holds no Event.
func (l *eventLog) read(line []byte) {
	event, err := core.UnmarshalEvent(line)
	if err != nil {
		return
	}
	l.events = append(l.events, event)
	if retried, ok := event.(core.ModelRetried); ok {
		l.clock.wait(waitOf(retried))
	}
}

// waitOf is how long the provider had the agent wait before it sent the request
// again.
func waitOf(e core.ModelRetried) time.Duration {
	return time.Duration(e.WaitMS * float64(time.Millisecond))
}

// agentClock ends a trial once the agent has used the time it may take. A wait
// the provider asks for is not the agent's time: it grows with the trials that
// play at once, and says nothing of the agent.
//
// [LIMITATION] a conversation has no Event for the waits of its sub-agents and of its Recaps, so those count as the agent's time.
type agentClock struct {
	timer *time.Timer
	end   time.Time
}

// startClock calls stop once the agent has used limit.
func startClock(limit time.Duration, stop func()) *agentClock {
	return &agentClock{timer: time.AfterFunc(limit, stop), end: time.Now().Add(limit)}
}

// wait moves the end by a wait that begins.
func (c *agentClock) wait(d time.Duration) {
	c.end = c.end.Add(d)
	c.timer.Reset(time.Until(c.end))
}
