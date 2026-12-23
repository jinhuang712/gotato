package window

import (
	"context"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// fakeLogs are the outputs of the background tasks of a fakeDaemon.
type fakeLogs struct {
	mu   sync.Mutex
	logs map[string]*fakeLog
	// asked counts the reads of each task.
	asked map[string]int
	// held, when a test sets it, holds back every answer until it closes, and
	// asking is told of each read that waits for it.
	held   chan struct{}
	asking chan struct{}
}

// fakeLog is what a task wrote, and how it stands.
type fakeLog struct {
	text  string
	ended bool
	err   error
}

// set gives a task its output, and end says it ended.
func (f *fakeLogs) set(id, text string, end bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.logs == nil {
		f.logs, f.asked = map[string]*fakeLog{}, map[string]int{}
	}
	f.logs[id] = &fakeLog{text: text, ended: end}
}

// add has a task write more.
func (f *fakeLogs) add(id, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logs[id].text += text
}

// fail has the reads of a task fail, or go well again with nil.
func (f *fakeLogs) fail(id string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logs[id].err = err
}

// hold holds back every answer until held closes, and returns what tells of
// each read that waits.
func (f *fakeLogs) hold(held chan struct{}) (asking chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.held, f.asking = held, make(chan struct{}, 64)
	return f.asking
}

// reads is how many times a task's output was read.
func (f *fakeLogs) reads(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked[id]
}

// TaskOutput answers as the Daemon does, for texts of ASCII.
func (d *fakeDaemon) TaskOutput(ctx context.Context, id string, from int64, limit int) (contract.TaskOutput, error) {
	f := &d.logs
	f.mu.Lock()
	held, asking := f.held, f.asking
	f.mu.Unlock()
	if held != nil {
		asking <- struct{}{}
		<-held
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	log := f.logs[id]
	if log == nil {
		return contract.TaskOutput{}, &client.Error{Status: 404, Code: string(models.CodeNotFound), Message: "no such task"}
	}
	f.asked[id]++
	if log.err != nil {
		return contract.TaskOutput{}, log.err
	}
	if limit == 0 {
		limit = contract.MaxTaskOutputBytes
	}
	size := int64(len(log.text))
	if from < 0 {
		from = max(0, from+size)
	}
	from = min(from, size)
	next := min(size, from+int64(limit))
	return contract.TaskOutput{Text: strings.Clone(log.text[from:next]), From: from, Next: next, Size: size, Running: !log.ended}, ctx.Err()
}
