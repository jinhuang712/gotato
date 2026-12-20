package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewAndErrorsDoNotRunThePrompt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(signInVariable, "")
	cmd := Command{OpenDesktop: func(string) error {
		t.Fatal("preview opened a window")
		return nil
	}}
	var out, notes bytes.Buffer
	code := cmd.Execute([]string{"run", "--desktop", "--dry-run", "--prompts", "-"}, strings.NewReader(`["a private prompt","second"]`), &out, &notes)
	var plan struct {
		Count   int  `json:"prompt_count"`
		Desktop bool `json:"desktop"`
	}
	if code != 0 || json.Unmarshal(out.Bytes(), &plan) != nil || plan.Count != 2 || !plan.Desktop || strings.Contains(out.String(), "private prompt") {
		t.Fatalf("invalid preview %d: %s %s", code, &out, &notes)
	}
	out.Reset()
	code = cmd.Execute([]string{"--json-errors", "run", "--desktop", "--temporary", "hello"}, nil, &out, &notes)
	if code != exitUsage || !json.Valid(notes.Bytes()) || out.Len() > 0 {
		t.Fatalf("invalid error output %d: %s %s", code, &out, &notes)
	}
	if _, err := os.Stat(filepath.Join(home, ".gotato")); !os.IsNotExist(err) {
		t.Fatal("preview or validation started the Daemon")
	}
}

func TestRunJSONDiagnosticsIncludeConfigWarnings(t *testing.T) {
	fakeProvider(t, pong)
	path := filepath.Join(os.Getenv("HOME"), ".config", "gotato", "models.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Replace(raw, []byte(`"endpoint"`), []byte(`"wrong_key":true,"endpoint"`), 1), 0600); err != nil {
		t.Fatal(err)
	}
	var out, notes bytes.Buffer
	code := (Command{}).Execute([]string{"--json-errors", "run", "--temporary", "ping"}, nil, &out, &notes)
	if code != 0 || !json.Valid(notes.Bytes()) || !strings.Contains(notes.String(), "wrong_key") {
		t.Fatalf("exit %d diagnostics %q", code, notes.String())
	}
}
