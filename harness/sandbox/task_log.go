package sandbox

import (
	"fmt"
	"os"
)

// taskLog is the file a background task prints to, by way of the pipe of its
// group, which writes to it one piece after the other.
type taskLog struct {
	file *os.File
	// limit is the most bytes of the task the file takes, and written is how
	// many it took.
	limit, written int
	// cut is set once the file ends with the line that says so.
	cut bool
}

// Write implements io.Writer. It takes everything, also what it drops.
//
// [LIVENESS] a server prints as long as it lives, and would fill the disk through its log.
func (l *taskLog) Write(p []byte) (int, error) {
	if l.cut {
		return len(p), nil
	}
	kept := p[:min(len(p), l.limit-l.written)]
	l.written += len(kept)
	_, err := l.file.Write(kept)
	if len(kept) < len(p) {
		l.cut = true
		_, _ = fmt.Fprintf(l.file, "\n[Output cut here: this log holds the first %d bytes, and what the task prints after them is dropped.]\n", l.limit)
	}
	return len(p), err
}

// close closes the file, to which nobody writes any more. A task may have no log.
func (l *taskLog) close() {
	if l != nil {
		_ = l.file.Close()
	}
}

// discard removes the log of a task that did not become one.
func (l *taskLog) discard() {
	if l != nil {
		l.close()
		_ = os.Remove(l.file.Name())
	}
}
