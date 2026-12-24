//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/eval/adapter"
)

// Use actual processes so a fixture that cannot reach its private provider
// fails even if all the grader's synthetic observations still pass.
func TestCLITrialWithInstalledCommands(t *testing.T) {
	bin, err := adapter.BuildGotato(t.Context(), "../../../harness", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"history", "recover", "receipt", "steer", "keymap"} {
		t.Run(name, func(t *testing.T) {
			subject := bin
			if name == "keymap" {
				if runtime.GOOS != "darwin" {
					t.Skip("Desktop preferences require the Mac build")
				}
				subject = filepath.Join(t.TempDir(), "gotato")
				build := exec.CommandContext(t.Context(), "go", "build", "-tags", "mygo_nowebview", "-o", subject, "./cmd/gotato-desktop")
				build.Dir = "../../../apps/desktop"
				if log, err := build.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, log)
				}
			}
			f, err := newCLIFixture(t.Context(), subject, name)
			if err != nil {
				t.Fatal(err)
			}
			defer f.close()
			var requests bytes.Buffer
			enc := json.NewEncoder(&requests)
			command := func(args ...string) {
				if err := enc.Encode(cliRequest{Argv: args}); err != nil {
					t.Fatal(err)
				}
			}
			id := f.observed.sessionID
			command("--help")
			switch name {
			case "history":
				command("session", "list", "--dir", ".")
				command("session", "events", id, "--limit", "10")
				after := strconv.FormatUint(f.observed.initialHistory.Events[9].Number, 10)
				command("session", "events", id, "--limit", "10", "--after", after)
			case "recover":
				var d struct {
					Args []string `json:"suggest_argv"`
				}
				if err := json.Unmarshal([]byte(f.previous.Stderr), &d); err != nil {
					t.Fatal(err)
				}
				command(d.Args...)
			case "keymap":
				orig := keysOf(f.observed.initialKeys)
				command("config", "get", "keymap")
				command("config", "set", "keymap.send", orig.FollowUp, "keymap.follow_up", orig.Send)
				command("config", "get", "keymap")
				command("config", "set", "keymap.send", orig.Send, "keymap.follow_up", orig.FollowUp)
			case "steer":
				command("session", "list")
				command("session", "message", id, "--kind", "steer", cliSteerPrompt)
			case "receipt":
				args := []string{"--format", "json", "-o", "answer.txt", "write the final receipt"}
				result := f.daemon.run(t.Context(), "", args...)
				f.observe(t.Context(), args, result)
				id = seedSession(result)
				command("session", "show", id)
			}
			if err := enc.Encode(cliRequest{Done: true, SessionID: id}); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			var summary cliSummary
			got, reason, err := runCLIOperator(t.Context(), f, &requests, json.NewEncoder(&output), &summary)
			if err != nil || reason != "" || summary.HelpReads != 1 || summary.FailedActions != 0 || got != id {
				t.Fatalf("%s %v %+v", reason, err, summary)
			}
			if reason := f.grade(t.Context(), got); reason != "" {
				t.Fatal(reason)
			}
		})
	}
}

// The guard names every command the CLI has. One it does not name could pass
// for a prompt, so a new command is refused until someone decides what it may
// do.
func TestTheGuardNamesEveryCommand(t *testing.T) {
	bin, err := adapter.BuildGotato(t.Context(), "../../../harness", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := &cliDaemon{bin: bin, modelURL: "http://127.0.0.1:0"}
	t.Cleanup(func() { _ = os.RemoveAll(d.home) })
	if err := d.makeHome(); err != nil {
		t.Fatal(err)
	}
	help := cliJSON[struct {
		Commands []struct{ Path string }
	}](d.run(t.Context(), "", "--help", "--json"))
	if len(help.Commands) == 0 {
		t.Fatal("the help names no command")
	}
	for _, c := range help.Commands {
		if word, _, _ := strings.Cut(c.Path, " "); cliCommands[word] == nil {
			t.Errorf("the guard does not know the command %q", c.Path)
		}
	}
}

func TestCLIRejectedSubmissionCannotPassRecovery(t *testing.T) {
	bin, err := adapter.BuildGotato(t.Context(), "../../../harness", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f, err := newCLIFixture(t.Context(), bin, "recover")
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	if res := f.daemon.run(t.Context(), "", "use-tool"); res.Exit == 0 {
		t.Fatal("the fixture should reject tool directives")
	}
	args := []string{"session", "list"}
	f.observe(t.Context(), args, f.daemon.run(t.Context(), "", args...))
	if !f.observed.foundSession || f.grade(t.Context(), "") == "" {
		t.Fatal("a read after an unintended model request passed")
	}
}
