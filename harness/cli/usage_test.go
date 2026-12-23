package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestUsageErrorsPointToSupportedHelp(t *testing.T) {
	cases := []struct {
		args, topic string
		desktop     bool
	}{
		{args: "config providers invalid", topic: "config providers"},
		{args: "task invalid", topic: "task"},
		{args: "help unknown", topic: ""},
		{args: "help config providers invalid", topic: "config providers"},
		{args: "--bad", topic: ""},
		{args: "--desktop hello", topic: ""},
		{args: "session open secret", topic: "session"},
		{args: "config get", topic: "config get", desktop: true},
		{args: "config get secret", topic: "config"},
	}
	for _, tc := range cases {
		t.Run(tc.args, func(t *testing.T) {
			var cmd Command
			if tc.desktop {
				cmd.Preferences = func(string, []string) (any, error) { return nil, ErrUsage }
			}
			var out, notes bytes.Buffer
			args := strings.Fields(tc.args)
			help := strings.Join(append(append([]string{"gotato"}, strings.Fields(tc.topic)...), "--help"), " ")
			if code := cmd.Execute(args, failingReader{}, &out, &notes); code != exitUsage || out.Len() != 0 || !strings.Contains(notes.String(), "See "+help+"\n") {
				t.Fatalf("exit %d, stdout %q, stderr %q, want usage help %q", code, &out, &notes, help)
			}
			notes.Reset()
			if code := cmd.Execute(strings.Fields(help)[1:], failingReader{}, &out, &notes); code != 0 || out.Len() == 0 || notes.Len() != 0 {
				t.Fatalf("help command %q exited %d, stdout %q, stderr %q", help, code, &out, &notes)
			}
		})
	}
}

func TestQueriesRejectRedundantOutputSelectorsOffline(t *testing.T) {
	// Finding the home directory would fail before any command reached the Daemon.
	t.Setenv("HOME", "")
	cases := []struct {
		args, topic string
		suggest     string
	}{
		{"session list --json", "session list", "session list"},
		{"session list --yaml --search secret", "session list", ""},
		{"session list --search secret --markdown", "session list", ""},
		{"session events secret --limit=1 --json", "session events", ""},
		{"session show secret --yaml", "session show", ""},
		{"task list --markdown", "task list", "task list"},
		{"workspace list --yaml", "workspace list", "workspace list"},
		{"config models default --json", "config models default", "config models default"},
		{"config models soft-ceiling --suggest --yaml", "config models soft-ceiling", "config models soft-ceiling --suggest"},
		{"config providers list --json", "config providers list", "config providers list"},
		{"version --json", "version", "version"},
	}
	for _, tc := range cases {
		t.Run(tc.args, func(t *testing.T) {
			args := append([]string{"--json-errors"}, strings.Fields(tc.args)...)
			var out, notes bytes.Buffer
			code := (Command{}).Execute(args, failingReader{}, &out, &notes)
			var got struct {
				Error   string   `json:"error"`
				Kind    string   `json:"kind"`
				Help    string   `json:"help"`
				Suggest []string `json:"suggest_argv"`
			}
			wantHelp := "gotato " + tc.topic + " --help"
			err := json.Unmarshal(notes.Bytes(), &got)
			notUsage := code != exitUsage || out.Len() != 0 || err != nil || got.Kind != "usage"
			noAdvice := !strings.Contains(got.Error, "already returns JSON") || got.Help != wantHelp || !slices.Equal(got.Suggest, strings.Fields(tc.suggest))
			if notUsage || noAdvice || strings.Contains(notes.String(), "secret") {
				t.Fatalf("exit %d, stdout %q, stderr %q, want help %q and suggested argv %q", code, &out, &notes, wantHelp, tc.suggest)
			}
		})
	}
}

func TestOutputSelectorValidationPreservesOperands(t *testing.T) {
	for _, args := range []string{
		"session list --search --json", "session list --search=--yaml", "session list --dir --markdown",
		"session events id --limit --json", "session message id Send --json", "session message id -- --yaml",
		"session rename id --json", "--dry-run -- --yaml", "--json CHECK",
		"config set KEY --json", "config providers add --json",
	} {
		cmd := Command{Preferences: func(string, []string) (any, error) { return nil, nil }}
		op, rest, ok := find(cmd.operations(), strings.Fields(args))
		if !ok {
			continue
		}
		_, err := op.parse(rest)
		if _, advised := errors.AsType[*outputUsageError](err); advised {
			t.Errorf("output validation for %q: %v", args, err)
		}
	}
}
