package sandbox

import (
	"bytes"
	"fmt"
	"os"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/models"
)

// The bounds of a command's output and of its progress reports.
const (
	// memoryOutputBytes is how much output is held in memory before all of it
	// goes to a file.
	memoryOutputBytes = 1 << 20
	// progressInterval is the shortest time between two progress flushes.
	progressInterval = 100 * time.Millisecond
	// progressPieceBytes is the most text one progress report carries.
	progressPieceBytes = 4 * 1024
	// progressMaxPieces and progressMaxBytes are what the runtime keeps of a
	// call's progress.
	progressMaxPieces = 1000
	progressMaxBytes  = 1 << 20
)

// output collects a command's stdout and stderr in arrival order. It keeps
// the last bytes for the result, all bytes in memory or in a file, and the
// bytes not yet reported as progress.
type output struct {
	dir      string
	progress models.ToolProgressFunc

	mu     sync.Mutex
	all    []byte   // every byte, until it spills to file
	file   *os.File // every byte, once past memoryOutputBytes
	tail   []byte   // the last maxResultBytes+1 bytes
	total  int
	breaks int // line ends seen
	last   byte
	err    error

	pending []byte
	pieces  int
	sent    int
	muted   bool
}

// newOutput returns an output that keeps a cut output in dir and reports
// progress to progress, which may be nil.
func newOutput(dir string, progress models.ToolProgressFunc) *output {
	return &output{dir: dir, progress: progress}
}

// Write takes the next bytes of the command's output.
func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.total += len(p)
	o.breaks += bytes.Count(p, []byte("\n"))
	if len(p) > 0 {
		o.last = p[len(p)-1]
	}
	o.tail = append(o.tail, p...)
	if extra := len(o.tail) - (maxResultBytes + 1); extra > 0 {
		o.tail = append(o.tail[:0], o.tail[extra:]...)
	}
	o.keep(p)
	if o.progress != nil && !o.muted {
		room := progressMaxBytes - o.sent - len(o.pending)
		o.pending = append(o.pending, p[:max(0, min(room, len(p)))]...)
	}
	return len(p), nil
}

// keep adds p to the whole output, moving it to a file past
// memoryOutputBytes. Caller holds o.mu.
func (o *output) keep(p []byte) {
	// [DATA-LOSS] once a file write fails the whole output is no longer kept, and the cut says so.
	if o.err != nil {
		return
	}
	if o.file == nil && len(o.all)+len(p) <= memoryOutputBytes {
		o.all = append(o.all, p...)
		return
	}
	if o.file == nil {
		if o.file, o.err = o.create(); o.err != nil {
			return
		}
		_, o.err = o.file.Write(o.all)
		o.all = nil
	}
	if o.err == nil {
		_, o.err = o.file.Write(p)
	}
}

// create makes the file a whole output is kept in, and its folder when it is
// missing.
func (o *output) create() (*os.File, error) {
	if err := os.MkdirAll(o.dir, scratchMode); err != nil {
		return nil, err
	}
	return os.CreateTemp(o.dir, "output-*.log")
}

// lines counts the lines of a text of size bytes with breaks line ends,
// the last ending in last.
func lines(size, breaks int, last byte) int {
	if size > 0 && last != '\n' {
		return breaks + 1
	}
	return breaks
}

// text returns the output for the result: the last lines within the caps,
// with a first line that names the saved file when it was cut.
func (o *output) text() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	shown := o.tail
	if o.total > maxResultBytes {
		shown = shown[1:]
		// [CONTRACT] a cut output starts at a line start.
		if o.tail[0] != '\n' {
			if i := bytes.IndexByte(shown, '\n'); i >= 0 && i+1 < len(shown) {
				shown = shown[i+1:]
			}
		}
	}
	shownLines := lines(len(shown), bytes.Count(shown, []byte("\n")), o.last)
	for shownLines > maxResultLines {
		shown = shown[bytes.IndexByte(shown, '\n')+1:]
		shownLines--
	}
	total := lines(o.total, o.breaks, o.last)
	if len(shown) == o.total {
		return string(shown)
	}
	return fmt.Sprintf("[Output cut: the last %d lines of %d. All of it: %s]\n", shownLines, total, o.save()) + string(shown)
}

// save writes the whole output to a file and returns its path, or why it
// could not. Caller holds o.mu.
func (o *output) save() string {
	if o.file == nil && o.err == nil {
		if o.file, o.err = o.create(); o.err == nil {
			_, o.err = o.file.Write(o.all)
		}
	}
	if o.err != nil {
		return "not kept, " + o.err.Error()
	}
	if err := o.file.Close(); err != nil {
		return "not kept, " + err.Error()
	}
	return o.file.Name()
}

// startProgress reports pending output every progressInterval until the
// returned function is called, which then reports what is left.
func (o *output) startProgress() (stop func()) {
	if o.progress == nil {
		return func() {}
	}
	quit, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(progressInterval)
		defer ticker.Stop()
		for {
			select {
			case <-quit:
				return
			case <-ticker.C:
				o.flush()
			}
		}
	}()
	return func() {
		close(quit)
		<-finished
		o.flush()
		if rest := o.takeRest(); rest != "" {
			o.progress(rest)
		}
	}
}

// flush reports the pending output in pieces of at most progressPieceBytes,
// keeping a rune cut at the end for the next flush.
func (o *output) flush() {
	for _, piece := range o.takePieces() {
		o.progress(piece)
	}
}

// takePieces removes the pending output that fits the runtime's bounds and
// returns it in pieces.
func (o *output) takePieces() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	var pieces []string
	for len(o.pending) > 0 && o.pieces < progressMaxPieces {
		n := runeEnd(o.pending[:min(len(o.pending), progressPieceBytes)])
		if n == 0 {
			break
		}
		pieces = append(pieces, string(o.pending[:n]))
		o.pending = o.pending[n:]
		o.pieces++
		o.sent += n
	}
	// [LIVENESS] past the runtime's bounds progress stops quietly and nothing more is held for it.
	if o.pieces >= progressMaxPieces {
		o.pending, o.muted = nil, true
	}
	return pieces
}

// takeRest removes what flush left pending, a rune cut by the command's end,
// and returns it when it fits the runtime's bounds.
func (o *output) takeRest() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	rest := string(o.pending)
	o.pending = nil
	if rest == "" || o.pieces >= progressMaxPieces {
		return ""
	}
	o.pieces++
	o.sent += len(rest)
	return rest
}

// runeEnd returns the length of b without a rune cut at its end.
func runeEnd(b []byte) int {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if utf8.FullRune(b[i:]) {
				return len(b)
			}
			return i
		}
	}
	return len(b)
}
