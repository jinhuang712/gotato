//go:build unix

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// waitGone waits until no process has pid.
func waitGone(t *testing.T, pid int) {
	t.Helper()
	testkit.Eventually(t, "the child to end", func() bool {
		return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
	})
}

// A timeout stops the whole group, a child process too, and keeps the output.
func TestBashTimeoutKillsChild(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "echo started; sleep 60 & echo $! > child.pid; wait", Timeout: 1})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "Timed out after 1 s.", "started")
	waitGone(t, childPID(t, filepath.Join(ws, "child.pid")))
}

// A canceled context stops the group and the call returns the context error.
func TestBashCancelKillsGroup(t *testing.T) {
	s, ws := newTestSandbox(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pidFile := filepath.Join(ws, "child.pid")
	go func() {
		childPID(t, pidFile)
		cancel()
	}()
	_, err := callWith(t, s, toolCall{ctx: ctx, id: contract.ToolBash, args: contract.BashArgs{Command: "sleep 60 & echo $! > child.pid; wait"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	waitGone(t, childPID(t, pidFile))
}

// A canceled command that ignores SIGTERM gives back what it printed before
// its group is killed, and Close returns only once the group is gone.
func TestBashCancelReturnsOutputBeforeTheKill(t *testing.T) {
	s, ws := newTestSandbox(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pidFile := filepath.Join(ws, "shell.pid")
	go func() {
		childPID(t, pidFile)
		cancel()
	}()
	r, err := callWith(t, s, toolCall{ctx: ctx, id: contract.ToolBash, args: contract.BashArgs{Command: "trap '' TERM; echo printed; echo $$ > shell.pid; while :; do sleep 0.1; done"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	wantContains(t, r, "printed")
	pid := childPID(t, pidFile)
	if err := syscall.Kill(pid, 0); err != nil {
		t.Errorf("the shell was gone when the call returned: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the shell runs on after Close: %v", err)
	}
}

// A server that a foreground command leaves behind is a background task like any
// other: the result names it, its log takes what it prints from then on, and it
// ends with the Session.
func TestWhatAForegroundCommandLeavesIsATask(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{
		Command: "sh -c 'echo $$ > child.pid; until [ -e go ]; do sleep 0.05; done; echo later; sleep 60' & echo first",
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	tasks := s.Tasks()
	if len(tasks) != 1 || !tasks[0].Running || tasks[0].Session != string(testSession) {
		t.Fatalf("tasks = %+v, want the one that was left", tasks)
	}
	left := tasks[0]
	want := fmt.Sprintf("first\n[Still running as background task %s (pid %d). Output: %s. Stop it with: kill -- -%d]", left.ID, left.PID, left.Log, left.PID)
	if textOf(r) != want || r.Metadata[contract.MetaTaskID] != left.ID || r.Metadata[contract.MetaExitCode] != "0" {
		t.Errorf("the result is %q with %v, want %q", textOf(r), r.Metadata, want)
	}
	writeFile(t, filepath.Join(ws, "go"), "")
	testkit.Eventually(t, "what it prints later", func() bool {
		out, err := s.TaskOutput(t.Context(), left.ID, 0, 100)
		return err == nil && out.Text == "later\n"
	})
	if err := s.Forget(testSession); err != nil {
		t.Fatal(err)
	}
	waitGone(t, childPID(t, filepath.Join(ws, "child.pid")))
}

// A process that prints elsewhere is a task too, whose result names no output.
func TestALeftProcessThatPrintsElsewhere(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "sleep 60 >/dev/null 2>&1 & echo $! > child.pid"})
	wantContains(t, r, "[Still running as background task ")
	if strings.Contains(textOf(r), "Output:") {
		t.Errorf("the result names an output that stays empty: %q", textOf(r))
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	waitGone(t, childPID(t, filepath.Join(ws, "child.pid")))
}

// A process that left the group of the command on purpose is nobody's task, and it
// goes on: what it prints later does not end it.
func TestAProcessOutsideTheCommandGoesOn(t *testing.T) {
	const line = "[A process outside this command goes on, and nobody watches it.]"
	// With job control each job of the shell gets a group of its own.
	const server = "set -m; (echo started; : > ready; until [ -e go ]; do sleep 0.05; done; echo later; echo last; : > done) &" +
		" until [ -e ready ]; do sleep 0.05; done"
	for command, want := range map[string]string{
		server:                             "started\n" + line,
		server + "; set +m; exec sleep 60": "Timed out after 1 s.\nstarted\n" + line,
	} {
		s, ws := newTestSandbox(t)
		r := call(t, s, contract.ToolBash, contract.BashArgs{Command: command, Timeout: 1})
		if textOf(r) != want || len(s.Tasks()) != 0 {
			t.Errorf("%q: the result is %q with %d tasks, want %q and none", command, textOf(r), len(s.Tasks()), want)
		}
		writeFile(t, filepath.Join(ws, "go"), "")
		testkit.Eventually(t, "the process to print on and end by itself", func() bool { _, err := os.Stat(filepath.Join(ws, "done")); return err == nil })
	}
}

// What ends with its shell, or right after it, is nobody's task, and all it
// prints is in the result.
func TestWhatEndsWithItsCommandIsNoTask(t *testing.T) {
	s, _ := newTestSandbox(t)
	for command, want := range map[string]string{
		"yes | head -n 1":                        "y\n",
		"(sleep 0.2; echo late) & echo at once":  "at once\nlate\n",
		"(sleep 0.2) >/dev/null 2>&1 & echo now": "now\n",
	} {
		r := call(t, s, contract.ToolBash, contract.BashArgs{Command: command})
		if textOf(r) != want || len(s.Tasks()) != 0 {
			t.Errorf("%s: %q with %d tasks, want %q and none", command, textOf(r), len(s.Tasks()), want)
		}
	}
}

// A task that does not end is not said to have: it stays in the list, and the
// Scratchpad it writes to stays with it.
func TestATaskThatDoesNotEndKeepsItsScratchpad(t *testing.T) {
	s, _ := newTestSandbox(t)
	id := startTask(t, s, "sleep 60")
	// A process that ended and was not waited for is still one of its group, and no signal takes it away.
	unreaped := exec.Command("sleep", "60")
	unreaped.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: s.Tasks()[0].PID}
	if err := unreaped.Start(); err != nil {
		t.Fatal(err)
	}
	log := s.Tasks()[0].Log
	if err := s.Forget(testSession); !models.IsCode(err, models.CodeInvalidState) {
		t.Errorf("Forget = %v though a process of the task is left, want it refused as invalid_state", err)
	}
	if _, err := os.Stat(log); err != nil || s.Running() != 1 {
		t.Errorf("the log is gone (%v) or the task is, %d run", err, s.Running())
	}
	_ = unreaped.Wait()
	if err := s.StopTask(id); err != nil {
		t.Errorf("StopTask once it can end: %v", err)
	}
	if err := s.Forget(testSession); err != nil || len(s.Tasks()) != 0 {
		t.Errorf("Forget = %v with %d tasks left", err, len(s.Tasks()))
	}
}

// Running the exact "Stop it with:" command from a background bash call kills
// both the wrapper shell and any child process it spawned.
func TestBackgroundTaskStopHintKillsChildProcessGroup(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "sleep 60 & echo $! > child.pid; wait", Background: true})
	wantStatus(t, r, models.ToolResultStatusOK)
	child := childPID(t, filepath.Join(ws, "child.pid"))
	_, cmd, ok := strings.Cut(textOf(r), "Stop it with: ")
	if !ok || !strings.HasPrefix(cmd, "kill -- -") {
		t.Fatalf("stop hint = %q, want kill -- -<pid>", textOf(r))
	}
	stop := call(t, s, contract.ToolBash, contract.BashArgs{Command: cmd})
	wantStatus(t, stop, models.ToolResultStatusOK)
	waitGone(t, child)
	testkit.Eventually(t, "background task stops", func() bool { return s.Running() == 0 })
}

// A background task whose wrapper shell exits immediately stays running while
// its spawned descendant occupies the process group, and StopTask kills it.
func TestBackgroundTaskDetachedDescendantStops(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{
		Command:    "sleep 60 >/dev/null 2>&1 & echo $! > child.pid",
		Background: true,
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	id := r.Metadata[contract.MetaTaskID]
	child := childPID(t, filepath.Join(ws, "child.pid"))
	if s.Running() != 1 {
		t.Fatalf("running = %d, want 1 while descendant lives", s.Running())
	}
	if err := s.StopTask(id); err != nil {
		t.Fatalf("StopTask: %v", err)
	}
	waitGone(t, child)
	if s.Running() != 0 {
		t.Fatalf("running = %d, want 0 after StopTask", s.Running())
	}
}

// A background task whose wrapper shell dies on SIGTERM while its descendant
// ignores SIGTERM still escalates to SIGKILL and cleans up the descendant.
func TestBackgroundTaskStubbornDescendantKilled(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{
		Command:    "sh -c 'trap \"\" TERM; echo $$ > child.pid; while :; do sleep 0.1; done' & wait",
		Background: true,
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	id := r.Metadata[contract.MetaTaskID]
	child := childPID(t, filepath.Join(ws, "child.pid"))
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := s.StopTask(id); err != nil {
			t.Errorf("StopTask: %v", err)
		}
	})
	wg.Go(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	wg.Wait()
	waitGone(t, child)
	if s.Running() != 0 {
		t.Fatalf("running = %d, want 0 after StopTask and Close", s.Running())
	}
}

// A foreground timeout kills a descendant that ignores SIGTERM even if the
// wrapper shell exits immediately on SIGTERM.
func TestBashTimeoutKillsStubbornDescendant(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{
		Command: "sh -c 'trap \"\" TERM; echo $$ > child.pid; while :; do sleep 0.1; done' & wait",
		Timeout: 1,
	})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "Timed out after 1 s.")
	waitGone(t, childPID(t, filepath.Join(ws, "child.pid")))
}

// A command finds the programs of CommandDir, and the person's own of the same
// name first.
func TestBashFindsTheCommandDir(t *testing.T) {
	theirs, ours := t.TempDir(), t.TempDir()
	for file, says := range map[string]string{
		filepath.Join(ours, "gotato-test-only"): "ours", filepath.Join(ours, "gotato-test-both"): "ours",
		filepath.Join(theirs, "gotato-test-both"): "theirs",
	} {
		if err := os.WriteFile(file, []byte("#!/bin/sh\necho "+says+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", theirs+string(os.PathListSeparator)+os.Getenv("PATH"))
	s, _ := newTestSandbox(t)
	localShellOf(t, s).commandDir = ours
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "gotato-test-only; gotato-test-both"})
	if got := textOf(r); got != "ours\ntheirs\n" {
		t.Fatalf("text = %q", got)
	}
}

// A task that prints without end fills its log up to the bound of a saved
// output, whose last line then says so, and goes on: both one started as a task
// and one that a command left behind.
func TestATaskThatPrintsWithoutEndFillsNoDisk(t *testing.T) {
	const limit = 1000
	const printing = "i=0; while [ $i -lt 300 ]; do echo 0123456789; i=$((i+1)); done; : > done; sleep 60"
	for name, args := range map[string]contract.BashArgs{
		"started as a task": {Command: printing, Background: true},
		"left behind":       {Command: "(until [ -e go ]; do sleep 0.05; done; " + printing + ") & :"},
	} {
		s, ws := newTestSandbox(t)
		localShellOf(t, s).logLimit = limit
		wantStatus(t, call(t, s, contract.ToolBash, args), models.ToolResultStatusOK)
		writeFile(t, filepath.Join(ws, "go"), "")
		testkit.Eventually(t, "all of it to be printed", func() bool { _, err := os.Stat(filepath.Join(ws, "done")); return err == nil })
		task := s.Tasks()[0]
		if !task.Running {
			t.Errorf("%s: the task ended", name)
		}
		if err := s.StopTask(task.ID); err != nil {
			t.Fatal(err)
		}
		const note = "\n[Output cut here: this log holds the first 1000 bytes, and what the task prints after them is dropped.]\n"
		log := readFile(t, task.Log)
		if kept, ok := strings.CutSuffix(log, note); !ok || kept != strings.Repeat("0123456789\n", 100)[:limit] {
			t.Errorf("%s: the log has %d bytes and ends with %q", name, len(log), log[max(0, len(log)-len(note)):])
		}
	}
}

// What a task that ended printed is whole in its log.
func TestTheLogOfATaskThatEndedIsWhole(t *testing.T) {
	s, _ := newTestSandbox(t)
	wantStatus(t, call(t, s, contract.ToolBash, contract.BashArgs{Command: "head -c 3000000 /dev/zero; echo last", Background: true}), models.ToolResultStatusOK)
	testkit.Eventually(t, "the task to end", func() bool { return s.Running() == 0 })
	if log := readFile(t, s.Tasks()[0].Log); len(log) != 3_000_005 || !strings.HasSuffix(log, "last\n") {
		t.Errorf("the log has %d bytes", len(log))
	}
}
