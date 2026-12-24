package sandbox

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"hash"
	"os"
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// The bounds of a command's output.
const (
	// memoryOutputBytes is how much output is held in memory before all of it
	// goes to a file.
	memoryOutputBytes = 1 << 20
	// maxSavedOutputBytes is the most of the output of one command, or of one
	// background task, saved to disk.
	// [LIVENESS] a runaway command cannot fill the disk through its saved output.
	maxSavedOutputBytes = 64 << 20
	// outputPartBytes and outputPartLines are the most a cut output keeps of
	// its start, and of its end.
	outputPartBytes = maxOutputBytes / 2
	outputPartLines = maxResultLines / 2
)

// output collects a command's stdout and stderr in arrival order. It keeps
// the first and the last bytes for the result, all bytes in memory or in a
// file up to maxSaved, and streams throttled progress through its tracker.
type output struct {
	// files keeps a cut output.
	files    keeper
	maxSaved int

	mu     sync.Mutex
	all    []byte    // every kept byte, until it spills to file
	file   *os.File  // every kept byte, once past memoryOutputBytes
	sum    hash.Hash // SHA-256 of the kept bytes for content deduplication
	saved  int       // bytes kept toward the saved file
	capped bool      // true once saved reached maxSaved
	head   []byte    // the first outputPartBytes bytes
	tail   []byte    // the last outputPartBytes+1 bytes
	total  int
	breaks int // line ends seen
	last   byte
	err    error

	progress progressTracker
}

// newOutput returns an output that keeps a cut output in files and reports
// progress to progress, which may be nil.
func newOutput(files keeper, progress models.ToolProgressFunc) *output {
	return &output{
		files:    files,
		maxSaved: maxSavedOutputBytes,
		sum:      sha256.New(),
		progress: progressTracker{report: progress},
	}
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
	o.progress.append(p)
	return len(p), nil
}

// keep adds p to the saved output, moving it to a temporary file past
// memoryOutputBytes and stopping once maxSaved bytes are kept. Caller holds o.mu.
func (o *output) keep(p []byte) {
	// [DATA-LOSS] once a file write fails the whole output is no longer kept, and the cut says so.
	if o.err != nil || o.capped || len(p) == 0 {
		return
	}
	p = o.clipToCap(p)
	if len(p) == 0 {
		return
	}
	_, _ = o.sum.Write(p)
	o.saved += len(p)
	if o.file == nil && len(o.all)+len(p) <= memoryOutputBytes {
		o.all = append(o.all, p...)
		return
	}
	o.writeToTemp(p)
}

func (o *output) clipToCap(p []byte) []byte {
	room := o.maxSaved - o.saved
	if room <= 0 {
		o.capped = true
		return nil
	}
	if len(p) > room {
		o.capped = true
		return p[:room]
	}
	return p
}

func (o *output) writeToTemp(p []byte) {
	if o.file == nil {
		if o.file, o.err = o.files.temp(); o.err != nil {
			return
		}
		_, o.err = o.file.Write(o.all)
		o.all = nil
	}
	if o.err == nil {
		_, o.err = o.file.Write(p)
	}
}

// errDiscarded is why nothing more of an output is kept.
var errDiscarded = errors.New("the output was discarded")

// discard ends the output: its temporary file goes, and what a command that is
// still being ended prints after this is dropped.
func (o *output) discard() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.dropTemp()
	// [LIVENESS] a canceled command that prints on would fill a new temporary file that nobody removes.
	o.err = errDiscarded
}

func (o *output) dropTemp() {
	if o.file == nil {
		return
	}
	name := o.file.Name()
	_ = o.file.Close()
	_ = os.Remove(name)
	o.file = nil
}

// save writes the kept output to a file named by its content and returns how
// the model finds it, or why it could not. The caller holds o.mu.
func (o *output) save() (contract.KeptFile, error) {
	if o.err != nil {
		o.dropTemp()
		return contract.KeptFile{}, o.err
	}
	name := nameKept(keptOutput, o.sum.Sum(nil), ".log")
	if o.file == nil {
		return o.files.keep(name, o.all)
	}
	temp := o.file
	o.file = nil
	if err := temp.Close(); err != nil {
		_ = os.Remove(temp.Name())
		return contract.KeptFile{}, err
	}
	return o.files.adopt(name, temp.Name())
}
