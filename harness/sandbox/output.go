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
	// outputPartBytes and outputPartLines are the most a cut output keeps of
	// its start, and of its end.
	outputPartBytes = maxOutputBytes / 2
	outputPartLines = maxResultLines / 2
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
// the first and the last bytes for the result, all bytes in memory or in a
// file, and the bytes not yet reported as progress.
type output struct {
	dir      string
	progress models.ToolProgressFunc

	mu     sync.Mutex
	all    []byte   // every byte, until it spills to file
	file   *os.File // every byte, once past memoryOutputBytes
	head   []byte   // the first outputPartBytes bytes
	tail   []byte   // the last outputPartBytes+1 bytes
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
	if room := outputPartBytes - len(o.head); room > 0 {
		o.head = append(o.head, p[:min(room, len(p))]...)
	}
	o.tail = append(o.tail, p...)
	if extra := len(o.tail) - (outputPartBytes + 1); extra > 0 {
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

// text returns the output for the result: all of it within the caps, or its
// first and its last lines around a line that says which lines were left out,
// how to read just those, and names the saved file.
func (o *output) text() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	total := lines(o.total, o.breaks, o.last)
	if o.total <= maxOutputBytes && total <= maxResultLines {
		return string(o.all)
	}
	// An output within the bytes and past the lines is still whole in memory.
	first, last, whole := o.all, o.all, true
	if o.total > maxOutputBytes {
		first = o.head
		last, whole = lineStart(o.tail)
	}
	first, last = startLines(first, outputPartLines), endLines(last, outputPartLines)
	from := bytes.Count(first, []byte("\n")) + 1
	to := total - lines(len(last), bytes.Count(last, []byte("\n")), o.last)
	if !whole {
		to++
	}
	// The read that returns just the lines left out, when the cut falls between lines.
	how := ""
	if whole && bytes.HasSuffix(first, []byte("\n")) {
		how = fmt.Sprintf(" Read them with read, offset=%d and limit=%d.", from, to-from+1)
	}
	note := fmt.Sprintf("[Output cut here: lines %d to %d of %d, %d of %d bytes.%s All of it: %s]\n", from, to, total, o.total-len(first)-len(last), o.total, how, o.save())
	if !bytes.HasSuffix(first, []byte("\n")) {
		note = "\n" + note
	}
	return string(first) + note + string(last)
}

// startLines returns the first whole lines of b, at most n of them. A b with
// no line end comes back without a rune cut at its end.
func startLines(b []byte, n int) []byte {
	end := 0
	for range n {
		i := bytes.IndexByte(b[end:], '\n')
		if i < 0 {
			break
		}
		end += i + 1
	}
	if end == 0 {
		return b[:runeEnd(b)]
	}
	return b[:end]
}

// endLines returns the last lines of b, at most n of them.
func endLines(b []byte, n int) []byte {
	start := len(b)
	if start > 0 && b[start-1] == '\n' {
		start--
	}
	for range n {
		start = bytes.LastIndexByte(b[:start], '\n')
		if start < 0 {
			return b
		}
	}
	return b[start+1:]
}

// lineStart returns tail, the end of an output with the byte before it, from
// its first line start, and whether it holds one. A tail inside one long
// line comes back without that byte and without a rune cut at its start.
func lineStart(tail []byte) (rest []byte, whole bool) {
	// [CONTRACT] the end of a cut output starts at a line start when it holds one.
	if i := bytes.IndexByte(tail, '\n'); i >= 0 && i+1 < len(tail) {
		return tail[i+1:], true
	}
	rest = tail[1:]
	for len(rest) > 0 && !utf8.RuneStart(rest[0]) {
		rest = rest[1:]
	}
	return rest, false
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
