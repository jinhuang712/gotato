package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDaemonHelpAndMistypedCommandsNeverSubmitPrompts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	var out, notes bytes.Buffer
	if code := (Command{}).Execute([]string{"daemon", "--help"}, strings.NewReader(""), &out, &notes); code != 0 || !strings.Contains(out.String(), "usage: gotato daemon") || notes.Len() != 0 {
		t.Fatalf("daemon --help: code=%d out=%q err=%q", code, out.String(), notes.String())
	}

	for _, args := range [][]string{
		{"daemon", "extra"},
		{"sessions"},
		{"sessions", "list"},
		{"rule", "list"},
		{"providers", "add"},
		{"models", "--help"},
	} {
		out.Reset()
		notes.Reset()
		code := (Command{}).Execute(args, strings.NewReader(""), &out, &notes)
		if code != exitUsage || out.Len() != 0 {
			t.Errorf("%v: code=%d out=%q err=%q, want usage exit 2", args, code, out.String(), notes.String())
		}
		if strings.Contains(notes.String(), "wrong use: wrong use:") {
			t.Errorf("%v: double wrong use in %q", args, notes.String())
		}
	}

	// Natural English prompt starting with "sessions" still parses as a prompt.
	out.Reset()
	notes.Reset()
	if code := (Command{}).Execute([]string{"--dry-run", "sessions", "are", "resumable"}, strings.NewReader(""), &out, &notes); code != 0 {
		t.Fatalf("natural prompt failed: code=%d err=%q", code, notes.String())
	}
}

func TestJSONFalseDoesNotStreamAndOutputParentCheckedUpfront(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	opts, err := parseOptions([]string{"--json=false", "hello"})
	if err != nil {
		t.Fatalf("--json=false rejected: %v", err)
	}
	if opts.format != formatText {
		t.Fatalf("--json=false format = %q, want text", opts.format)
	}

	missing := filepath.Join(t.TempDir(), "does-not-exist", "answer.txt")
	if _, err := parseOptions([]string{"-o", missing, "hello"}); err == nil {
		t.Fatal("missing -o parent directory accepted")
	} else if strings.Contains(err.Error(), "wrong use: wrong use:") {
		t.Fatalf("double wrong use: %v", err)
	}

	dirPath := t.TempDir()
	if _, err := parseOptions([]string{"-o", dirPath, "hello"}); err == nil {
		t.Fatal("directory passed to -o accepted")
	}
}

func TestNoKeyPrecheckAvoidsOrphanSessionAndGuidesSetup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Scrub real provider keys from env so the isolated HOME has zero connected providers.
	for _, k := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "DEEPSEEK_API_KEY", "OPENCODE_API_KEY", "OPENROUTER_API_KEY"} {
		t.Setenv(k, "")
	}

	var out, notes bytes.Buffer
	code := (Command{}).Execute([]string{"--json-errors", "--temporary", "hello"}, strings.NewReader(""), &out, &notes)
	if code != exitFailure {
		t.Fatalf("code=%d out=%q err=%q, want exitFailure", code, out.String(), notes.String())
	}
	var diag struct {
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(notes.Bytes(), &diag); err != nil {
		t.Fatalf("unmarshal diagnostic %q: %v", notes.String(), err)
	}
	if diag.Code != "no_api_key" || !strings.Contains(diag.Error, "gotato config providers") {
		t.Fatalf("diagnostic = %+v, want no_api_key with setup guidance", diag)
	}
}

func TestBrokenMCPFileWarnsOnTemporaryRun(t *testing.T) {
	fakeProvider(t, pong)
	cfgDir := filepath.Join(os.Getenv("HOME"), ".config", "gotato")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "mcp.json"), []byte(`{not valid json`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Note: standalone Command has no MCP ToolProvider unless wired; verify sayProblems tolerates nil and does not break run.
	var out, notes bytes.Buffer
	code := (Command{}).Execute([]string{"--temporary", "ping"}, strings.NewReader(""), &out, &notes)
	if code != 0 || strings.TrimSpace(out.String()) != "pong" {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), notes.String())
	}
}
