package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/contract"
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
		Code   string `json:"code"`
		NotRun bool   `json:"not_run"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(notes.Bytes(), &diag); err != nil {
		t.Fatalf("unmarshal diagnostic %q: %v", notes.String(), err)
	}
	if diag.Code != "no_api_key" || !diag.NotRun || !strings.Contains(diag.Error, "gotato config providers key set <provider>") {
		t.Fatalf("diagnostic = %+v, want no_api_key with not_run=true and key set guidance", diag)
	}

	// --format json still writes a structured failure receipt to stdout.
	out.Reset()
	notes.Reset()
	code = (Command{}).Execute([]string{"--temporary", "--format", "json", "hello"}, strings.NewReader(""), &out, &notes)
	if code != exitFailure {
		t.Fatalf("--format json code=%d err=%q, want exitFailure", code, notes.String())
	}
	var rc receipt
	if err := json.Unmarshal(out.Bytes(), &rc); err != nil || rc.Status != "failed" || !strings.Contains(rc.Error, "gotato config providers") {
		t.Fatalf("json receipt = %q (err=%v), want failed receipt", out.String(), err)
	}
}

type brokenMCPProvider struct{}

func (brokenMCPProvider) Name() string                                             { return "mcp" }
func (brokenMCPProvider) Pin() (harness.ToolPin, bool)                             { return nil, false }
func (brokenMCPProvider) Close() error                                             { return nil }
func (brokenMCPProvider) Servers() []contract.MCPServerInfo                        { return nil }
func (brokenMCPProvider) Processes(context.Context) map[string]contract.MCPProcess { return nil }
func (brokenMCPProvider) Mount(mux *http.ServeMux, _ func()) {
	mux.HandleFunc("GET "+contract.RouteMCPServers, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(contract.MCPServerList{
			Problems: []contract.Problem{{Path: "/tmp/mcp.json", Why: "invalid character 'x'"}},
		})
	})
}

func TestBrokenMCPFileWarnsOnTemporaryRun(t *testing.T) {
	fakeProvider(t, pong)
	cmd := Command{NewToolProvider: func(string) harness.ToolProvider { return brokenMCPProvider{} }}
	var out, notes bytes.Buffer
	code := cmd.Execute([]string{"--temporary", "ping"}, strings.NewReader(""), &out, &notes)
	if code != 0 || strings.TrimSpace(out.String()) != "pong" {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), notes.String())
	}
	if !strings.Contains(notes.String(), "mcp.json") || !strings.Contains(notes.String(), "invalid character") {
		t.Fatalf("stderr = %q, want mcp.json warning", notes.String())
	}
}

func TestPipedStdinCombinesWithPromptWordsAndIgnoresCharDevice(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.WriteString("  extra piped input\n")
	_ = w.Close()
	defer func() { _ = r.Close() }()

	got, err := (typed{words: []string{"summarize", "this"}}).prompt(r)
	if err != nil || got != "summarize this\n\nextra piped input" {
		t.Fatalf("pipe + words = %q (%v), want combined prompt", got, err)
	}

	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = devNull.Close() }()
	got, err = (typed{words: []string{"only", "words"}}).prompt(devNull)
	if err != nil || got != "only words" {
		t.Fatalf("char device + words = %q (%v), want only words", got, err)
	}
}

func TestPipedStdinRespectsTimeoutAndCancel(t *testing.T) {
	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close(); _ = pr.Close() })

	var out, errBuf bytes.Buffer
	code := (Command{}).Execute([]string{"--dry-run", "--timeout", "80ms", "hello"}, pr, &out, &errBuf)
	if code != exitTimeout {
		t.Fatalf("open pipe with --timeout returned exit %d, want %d (err=%q)", code, exitTimeout, errBuf.String())
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := (typed{words: []string{"hello"}}).promptCombined(ctx, pr, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ctx returned %v, want context.Canceled", err)
	}

	// Operational subcommands like `session message` never block on an open pipe when text is given.
	got, err := (typed{words: []string{"stop", "now"}}).promptExplicit(context.Background(), pr)
	if err != nil || got != "stop now" {
		t.Fatalf("promptExplicit with open pipe = %q (%v), want %q", got, err, "stop now")
	}

	// Bare `--` opts out of stdin and fails with usage error rather than reading piped content.
	var bareOut, bareErr bytes.Buffer
	code = (Command{}).Execute([]string{"--dry-run", "--"}, strings.NewReader("private piped data"), &bareOut, &bareErr)
	if code != exitUsage || !strings.Contains(bareErr.String(), "no prompt given") {
		t.Fatalf("bare `--` with stdin returned code=%d out=%q err=%q, want usage error", code, bareOut.String(), bareErr.String())
	}
}
