package processgroup

import (
	"io"
	"os"
	"os/exec"
	"sync"
)

// printed reads what a group prints through pipes of its own, and hands it on.
//
// A pipe is read until its last writer ends, also when that is a process that
// left the group on purpose, such as a server in a session of its own: a pipe
// that nobody reads ends who writes to it. Nothing waits for such a reader. It
// ends with the Daemon at the latest, and the next line of a process that still
// prints then may end that process.
type printed struct {
	mu sync.Mutex
	// moved takes what is printed from now on in place of the writers of the
	// command, once it is set.
	moved io.Writer
	// theirs are the ends of the pipes that the command writes to.
	theirs []*os.File
	pipes  sync.WaitGroup
	// silent is closed once nobody can write to a pipe any more.
	silent chan struct{}
}

// readPrinted puts a pipe in the place of each writer of cmd that is no file. A
// file is the command's own to write to, as it is for exec.Cmd.
func readPrinted(cmd *exec.Cmd) (*printed, error) {
	p := &printed{silent: make(chan struct{})}
	stdout, err := p.pipe(cmd.Stdout)
	if err != nil {
		return nil, err
	}
	stderr := stdout
	if cmd.Stderr != cmd.Stdout {
		if stderr, err = p.pipe(cmd.Stderr); err != nil {
			p.started()
			return nil, err
		}
	}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return p, nil
}

// pipe is what a command writes to for to: a pipe that is read into it, or to
// itself when it is a file or none.
func (p *printed) pipe(to io.Writer) (io.Writer, error) {
	if _, isFile := to.(*os.File); isFile || to == nil {
		return to, nil
	}
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	p.theirs = append(p.theirs, write)
	p.pipes.Go(func() {
		_, _ = io.Copy(printer{p: p, to: to}, read)
		_ = read.Close()
	})
	return write, nil
}

// started lets go of the ends that the command has now, or never gets when it
// did not start.
func (p *printed) started() {
	for _, write := range p.theirs {
		_ = write.Close()
	}
	go func() {
		p.pipes.Wait()
		close(p.silent)
	}()
}

// printer hands on what comes through one pipe.
type printer struct {
	p  *printed
	to io.Writer
}

// Write implements io.Writer.
func (w printer) Write(b []byte) (int, error) {
	w.p.mu.Lock()
	defer w.p.mu.Unlock()
	to := w.to
	if w.p.moved != nil {
		to = w.p.moved
	}
	// [LIVENESS] what cannot be written, such as on a full disk, is dropped: a command whose output nobody reads is ended by its next word.
	_, _ = to.Write(b)
	return len(b), nil
}
