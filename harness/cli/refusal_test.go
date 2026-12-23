package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A wrong use is refused with the usage error, which makes exit code 2, and
// nothing is sent to the provider.
func TestAWrongUseIsRefusedBeforeAnythingRuns(t *testing.T) {
	cases := map[string]struct {
		stdin string
		args  []string
	}{
		"unknown flag":                   {"", []string{"--bogus", "ping"}},
		"no prompt":                      {"  \n", []string{"--temporary"}},
		"no prompt on the default mode":  {"", nil},
		"prompts with words":             {"", []string{"--temporary", "--prompts", "p.json", "ping"}},
		"temporary with continue":        {"", []string{"--temporary", "--continue", "ping"}},
		"temporary with session":         {"", []string{"--temporary", "--resume", "x", "ping"}},
		"continue with session":          {"", []string{"--continue", "--resume", "x", "ping"}},
		"a flag that needs a value":      {"", []string{"--model"}},
		"a bad value for a boolean flag": {"", []string{"--json=maybe", "ping"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := &requests{}
			fakeProvider(t, got.ServeHTTP)
			_, _, err := invoke(context.Background(), tc.stdin, tc.args...)
			if !errors.Is(err, ErrUsage) || exitCode(err) != 2 {
				t.Errorf("the error is %v with exit code %d, want the usage error and 2", err, exitCode(err))
			}
			if n := len(got.seen()); n != 0 {
				t.Errorf("%d requests were sent, want none", n)
			}
		})
	}
}

// A wrong use makes the command exit 2 and say how to use it on standard
// error, with nothing on standard output.
func TestAWrongUseSaysTheUsageAndExits2(t *testing.T) {
	var out, notes bytes.Buffer
	code := (Command{}).Execute([]string{"--bogus"}, strings.NewReader(""), &out, &notes)
	if code != 2 || out.Len() != 0 || !strings.Contains(notes.String(), "gotato --help") {
		t.Errorf("exit %d, printed %q, said %q; want 2, nothing, and the usage", code, out.String(), notes.String())
	}
}

// A person who asks for help is told how to use the command on standard
// output, and that is no failure.
func TestHelpSaysTheUsageAndExits0(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		var out, notes bytes.Buffer
		code := (Command{}).Execute([]string{flag}, strings.NewReader(""), &out, &notes)
		if code != 0 || notes.Len() != 0 || !strings.Contains(out.String(), "usage: gotato ") {
			t.Errorf("%s: exit %d, printed %q, said %q; want 0, the usage, and nothing", flag, code, out.String(), notes.String())
		}
	}
}

// The exit code is 0 for success, 1 for a failure, 2 for a wrong use and 130
// after Control+C, whatever the error is wrapped in.
func TestExitCodes(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{nil, 0},
		{errors.New("a Run failed"), 1},
		{errNoConversation, 1},
		{ErrUsage, 2},
		{errors.Join(errors.New("x"), ErrUsage), 2},
		{errInterrupted, 130},
		{errors.Join(errInterrupted, errors.New("abort failed")), 130},
	}
	for _, tc := range cases {
		if got := exitCode(tc.err); got != tc.want {
			t.Errorf("exitCode(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}

// A prompts file that is not a list of prompts, or a missing one, is an
// error, and the file is read as the prompts of a run.
func TestPromptsThatCannotBeReadAreAnError(t *testing.T) {
	dir := t.TempDir()
	bad := map[string]string{"empty": `[]`, "blank": `["a", " "]`, "not a list": `"a"`}
	for name, content := range bad {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := promptsOf(&options{promptsFile: path}, strings.NewReader("")); err == nil {
			t.Errorf("%s: no error for %s", name, content)
		}
	}
	if _, err := promptsOf(&options{promptsFile: filepath.Join(dir, "missing")}, strings.NewReader("")); err == nil {
		t.Error("no error for a missing prompts file")
	}
	got, err := promptsOf(&options{promptsFile: writePrompts(t, "a", "b")}, strings.NewReader(""))
	if err != nil || len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("prompts = %v, %v, want a and b", got, err)
	}
}
