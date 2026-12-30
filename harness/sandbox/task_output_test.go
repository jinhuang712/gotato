package sandbox

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/processgroup"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// readOutput reads a task's output and fails the test on an error.
func readOutput(t *testing.T, s *Sandbox, id string, from int64, limit int) contract.TaskOutput {
	t.Helper()
	out, err := s.TaskOutput(context.Background(), id, from, limit)
	if err != nil {
		t.Fatalf("TaskOutput(%d, %d): %v", from, limit, err)
	}
	return out
}

// A range covers whole runes, its offsets count bytes, and a rune that is not
// written to its end is left for the next read while the task runs.
func TestTaskBytesText(t *testing.T) {
	t.Parallel()
	const log = "ab你好\xff\n🙂z" // a b 你=2..4 好=5..7 ff=8 \n=9 🙂=10..13 z=14
	for _, c := range []struct {
		name       string
		log        string
		from       int64
		limit      int
		running    bool
		text       string
		start, end int64
	}{
		{"all", log, 0, 100, false, "ab你好\uFFFD\n🙂z", 0, 15},
		{"the end cuts a rune", log, 0, 4, false, "ab", 0, 2},
		{"the next range", log, 2, 4, false, "你", 2, 5},
		{"a range of one rune", log, 10, 4, false, "🙂", 10, 14},
		{"the start is inside a rune", log, 3, 100, false, "好\uFFFD\n🙂z", 5, 15},
		{"the tail starts inside a rune", log, -3, 100, false, "z", 14, 15},
		{"the tail", log, -5, 100, false, "🙂z", 10, 15},
		{"a tail longer than the log", log, -100, 5, false, "ab你", 0, 5},
		{"the farthest tail", log, math.MinInt64, 5, false, "ab你", 0, 5},
		{"the end", log, 15, 100, false, "", 15, 15},
		{"past the end", log, 99, 100, false, "", 15, 15},
		{"empty", "", 0, 100, true, "", 0, 0},
		{"half a rune, running", "a\xe4\xbd", 0, 100, true, "a", 0, 1},
		{"half a rune, ended", "a\xe4\xbd", 0, 100, false, "a\uFFFD\uFFFD", 0, 3},
		{"a tail in half a rune, running", "a\xe4\xbd", -1, 100, true, "", 3, 3},
		{"stray bytes", "\x80\x80\x80\x80", 1, 100, true, "\uFFFD\uFFFD\uFFFD", 1, 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := t.TempDir() + "/task.log"
			if err := os.WriteFile(path, []byte(c.log), 0o600); err != nil {
				t.Fatal(err)
			}
			s, _ := newTestSandbox(t)
			group, err := processgroup.Start(exec.Command("sleep", "60"))
			if err != nil {
				t.Fatal(err)
			}
			localShellOf(t, s).tasks.list = []*task{{info: contract.TaskInfo{ID: "t", Log: path, Running: c.running}, group: group, settled: closedChan()}}
			got := readOutput(t, s, "t", c.from, c.limit)
			want := contract.TaskOutput{Text: c.text, From: c.start, Next: c.end, Size: int64(len(c.log)), Running: c.running}
			if got != want {
				t.Errorf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

func closedChan() chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

// A Client that asks again from Next reads all of what a task writes while it
// writes, and learns how it ended.
func TestTaskOutputPagesWhileTheTaskWrites(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	id := startTask(t, s, `printf 'one \344\275'; until [ -e go ]; do sleep 0.02; done; printf '\240 two\n'; exit 3`)
	testkit.Eventually(t, "the first half", func() bool { return readOutput(t, s, id, 0, 100).Size == 6 })
	first := readOutput(t, s, id, 0, 100)
	if first.Text != "one " || first.Next != 4 || !first.Running {
		t.Fatalf("the first read = %+v", first)
	}
	_ = call(t, s, contract.ToolBash, contract.BashArgs{Command: "touch go"})
	testkit.Eventually(t, "the end", func() bool { return !readOutput(t, s, id, 0, 100).Running })
	rest := readOutput(t, s, id, first.Next, 100)
	if rest.Text != "你 two\n" || rest.Next != rest.Size || rest.ExitCode != 3 {
		t.Fatalf("the rest = %+v", rest)
	}
	var all strings.Builder
	for at := int64(0); at < rest.Size; {
		page := readOutput(t, s, id, at, 4)
		all.WriteString(page.Text)
		at = page.Next
	}
	if all.String() != "one 你 two\n" {
		t.Errorf("the pages = %q", all.String())
	}
}

// An unknown task, a log that was removed and a log that became a link each
// answer an error of their own kind.
func TestTaskOutputErrors(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	id := startTask(t, s, "echo hi")
	ctx := context.Background()
	if _, err := s.TaskOutput(ctx, "../"+id, 0, 100); !models.IsCode(err, models.CodeNotFound) {
		t.Errorf("an unknown task: %v, want not_found", err)
	}
	log := s.Tasks()[0].Log
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TaskOutput(ctx, id, 0, 100); !models.IsCode(err, contract.CodeOutputGone) {
		t.Errorf("a removed log: %v, want %s", err, contract.CodeOutputGone)
	}
	secret := t.TempDir() + "/secret"
	if err := errors.Join(os.WriteFile(secret, []byte("secret"), 0o600), os.Symlink(secret, log)); err != nil {
		t.Fatal(err)
	}
	if out, err := s.TaskOutput(ctx, id, 0, 100); !models.IsCode(err, contract.CodeOutputGone) {
		t.Errorf("a link in place of the log: %+v, %v, want %s", out, err, contract.CodeOutputGone)
	}
}

// readableExecutor is a remote backend that gives the output of its tasks.
type readableExecutor struct {
	fakeSpillExecutor

	log string
}

func (e *readableExecutor) ReadTaskOutput(_ context.Context, id string, from int64, limit int) (TaskBytes, error) {
	if id != "remote-1" {
		return TaskBytes{}, fs.ErrNotExist
	}
	size := int64(len(e.log))
	if from < 0 {
		from = max(0, from+size)
	}
	return TaskBytes{Data: []byte(e.log[from:min(from+int64(limit), size)]), From: from, Size: size}, nil
}

// The output of a custom backend is read through its TaskOutputReader, and is
// unavailable without one.
func TestTaskOutputOfAnExecutor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, c := range []struct {
		name string
		exec Executor
		code models.ErrorCode
	}{
		{"with a reader", &readableExecutor{log: "x你好\n"}, ""},
		{"without one", &fakeSpillExecutor{}, contract.CodeOutputUnavailable},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, err := New(Config{Workspace: func(models.SessionID) (string, error) { return "vm://a", nil }, Executor: c.exec})
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				_ = call(t, s, contract.ToolBash, contract.BashArgs{Command: "serve", Background: true})
			}
			out, err := s.TaskOutput(ctx, "remote-1", -5, 100)
			if c.code != "" {
				if !models.IsCode(err, c.code) {
					t.Errorf("err = %v, want %s", err, c.code)
				}
				return
			}
			if want := (contract.TaskOutput{Text: "好\n", From: 4, Next: 8, Size: 8, Running: true}); err != nil || out != want {
				t.Errorf("out = %+v, %v, want %+v", out, err, want)
			}
			if _, err := s.TaskOutput(ctx, "remote-2", 0, 100); !models.IsCode(err, contract.CodeOutputGone) {
				t.Errorf("output that is gone: %v, want %s", err, contract.CodeOutputGone)
			}
		})
	}
}
