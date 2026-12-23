package sandbox

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// The bounds of a command's output.
const (
	// memoryOutputBytes is how much output is held in memory before all of it
	// goes to a file.
	memoryOutputBytes = 1 << 20
	// outputNameBytes is how much of a saved output's hash names its file.
	outputNameBytes = 8
	// maxSavedOutputBytes is the most of one command's output saved to disk.
	// [LIVENESS] a runaway command cannot fill the disk through its saved output.
	maxSavedOutputBytes = 64 << 20
	// maxSessionOutputsBytes is the most saved bash output kept in one
	// Session's Scratchpad before older saved outputs are evicted.
	// [LIVENESS] a long Session's saved outputs stay bounded on disk.
	maxSessionOutputsBytes = 256 << 20
	// outputPartBytes and outputPartLines are the most a cut output keeps of
	// its start, and of its end.
	outputPartBytes = maxOutputBytes / 2
	outputPartLines = maxResultLines / 2
)

// output collects a command's stdout and stderr in arrival order. It keeps
// the first and the last bytes for the result, all bytes in memory or in a
// file up to maxSaved, and streams throttled progress through its tracker.
type output struct {
	dir string
	// spill saves a cut output elsewhere when the Executor keeps its own files,
	// and is nil otherwise.
	spill outputSpillFunc
	// readOn is how the model is told to read the lines left out.
	readOn   readHint
	maxSaved int
	maxDir   int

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

// outputSpillFunc saves a cut output and returns the reference shown to the
// model.
type outputSpillFunc func(name string, data []byte) (string, error)

// newOutput returns an output that keeps a cut output in dir and reports
// progress to progress, which may be nil.
func newOutput(dir string, progress models.ToolProgressFunc) *output {
	return &output{
		dir:      dir,
		readOn:   readWithRead,
		maxSaved: maxSavedOutputBytes,
		maxDir:   maxSessionOutputsBytes,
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
	if o.maxSaved <= 0 {
		return p
	}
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

// create makes the temporary file a spilled output writes to before save
// renames or deduplicates it, creating its folder when it is missing.
func (o *output) create() (*os.File, error) {
	if o.dir == "" {
		if o.spill == nil {
			return nil, errors.New("no scratchpad configured")
		}
		return os.CreateTemp("", ".gotato-output-*.tmp")
	}
	if err := os.MkdirAll(o.dir, scratchMode); err != nil {
		return nil, err
	}
	return os.CreateTemp(o.dir, ".output-*.tmp")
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

// save writes the kept output to a content-addressed file and returns its path,
// or why it could not. Identical outputs reuse the existing file so printing a
// saved output whole does not save a second copy. Caller holds o.mu.
func (o *output) save() (string, error) {
	if o.err != nil {
		o.dropTemp()
		return "", o.err
	}
	name := fmt.Sprintf("output-%x.log", o.sum.Sum(nil)[:outputNameBytes])
	if o.spill != nil {
		return o.saveThroughSpill(name)
	}
	if o.dir == "" {
		o.dropTemp()
		return "", errors.New("no scratchpad configured")
	}
	target := filepath.Join(o.dir, name)
	if hasMatchingFile(target, int64(o.saved)) {
		o.dropTemp()
		now := time.Now()
		_ = os.Chtimes(target, now, now)
		pruneSavedOutputs(o.dir, target, o.maxDir)
		return target, nil
	}
	if o.file == nil {
		if o.file, o.err = o.create(); o.err == nil {
			_, o.err = o.file.Write(o.all)
		}
		if o.err != nil {
			o.dropTemp()
			return "", o.err
		}
	}
	temp := o.file.Name()
	err := o.file.Close()
	o.file = nil
	if err != nil {
		_ = os.Remove(temp)
		return "", err
	}
	if err := os.Rename(temp, target); err != nil {
		_ = os.Remove(temp)
		return "", err
	}
	pruneSavedOutputs(o.dir, target, o.maxDir)
	return target, nil
}

func (o *output) saveThroughSpill(name string) (string, error) {
	data := o.all
	if o.file != nil {
		temp := o.file.Name()
		err := o.file.Close()
		o.file = nil
		defer func() { _ = os.Remove(temp) }()
		if err != nil {
			return "", err
		}
		data, err = os.ReadFile(temp)
		if err != nil {
			return "", err
		}
	}
	return o.spill(name, data)
}
