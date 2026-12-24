package sandbox

import (
	"io"
	"os"
	"sync"
	"time"
)

// outlet reads what a command and all it starts print, for as long as one of
// them may, and hands it on to a writer that may change meanwhile.
type outlet struct {
	mu   sync.Mutex
	to   io.Writer
	read *os.File
	// ended is closed once nobody can print any more, or the outlet was closed.
	ended chan struct{}
}

// newOutlet returns an outlet to the writer to, and the file that a command
// prints to. The caller closes the file once the command has it.
func newOutlet(to io.Writer) (*outlet, *os.File, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	o := &outlet{to: to, read: read, ended: make(chan struct{})}
	go func() {
		defer close(o.ended)
		_, _ = io.Copy(o, read)
		_ = read.Close()
	}()
	return o, write, nil
}

// Write hands on what was printed.
func (o *outlet) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	// [LIVENESS] what cannot be written, such as on a full disk, is dropped: a command whose output nobody reads is ended by its next word.
	_, _ = o.to.Write(p)
	return len(p), nil
}

// turn hands on to another writer from now on.
func (o *outlet) turn(to io.Writer) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.to = to
}

// drain reads what a command that was ended still left, and closes the outlet.
func (o *outlet) drain() {
	late := time.NewTimer(endGrace)
	defer late.Stop()
	select {
	case <-o.ended:
	case <-late.C:
		o.close()
	}
}

// close reads no more, also when a process outside the group of the command
// could still print.
func (o *outlet) close() {
	_ = o.read.Close()
	<-o.ended
}
