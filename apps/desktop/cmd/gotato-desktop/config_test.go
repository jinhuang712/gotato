package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A packaged CLI and the window share one binary. CLI reads and writes
// do not open a window or need a running service.
func TestDesktopConfig(t *testing.T) {
	home := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := runConfig(t.Context(), home, args, strings.NewReader(""), &out); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return strings.TrimSpace(out.String())
	}
	if got := run("models", "--help"); !strings.Contains(got, "models list") {
		t.Fatal(got)
	}
	if got := run("get", "theme"); got != `"system"` {
		t.Fatal(got)
	}
	run("set", "theme", "dark", "keymap.new_conversation", "CmdOrCtrl+Shift+N", "wrap_code", "false", "zoom", "1.25")
	if got := run("get", "keymap.new_conversation"); got != `"CmdOrCtrl+Shift+N"` {
		t.Fatal(got)
	}
	var saved map[string]any
	if err := json.Unmarshal([]byte(run("list")), &saved); err != nil || saved["theme"] != "dark" || saved["wrap_code"] != false || saved["zoom"] != 1.25 {
		t.Fatalf("settings: %v (%v)", saved, err)
	}
	run("reset", "theme", "keymap.new_conversation")
	if run("get", "theme") != `"system"` || run("get", "keymap.new_conversation") != `"CmdOrCtrl+N"` || run("get", "wrap_code") != "false" {
		t.Fatal(run("list"))
	}
	run("set", "keymap.send", "CmdOrCtrl+Enter", "keymap.follow_up", "Enter")
	if got := run("get", "keymap.send"); got != `"CmdOrCtrl+Enter"` {
		t.Fatal(got)
	}
	run("reset", "keymap")
	if run("get", "keymap.send") != `"Enter"` || run("get", "keymap.follow_up") != `"CmdOrCtrl+Enter"` {
		t.Fatal(run("get", "keymap"))
	}
}

func TestConfigRejectsBadEditsTogether(t *testing.T) {
	home := t.TempDir()
	for _, args := range [][]string{
		{"set", "theme", "dark", "keymap.kind", "CmdOrCtrl+O"},
		{"set", "theme", "dark", "keymap.new_conversation", "CmdOrCtrl+O"},
		{"set", "theme", "sepia"}, {"set", "theme"}, {"reset", "seen"},
	} {
		var out bytes.Buffer
		if err := runConfig(t.Context(), home, args, strings.NewReader(""), &out); !errors.Is(err, errConfigUsage) {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".gotato", "window.json")); !os.IsNotExist(err) {
		t.Fatalf("invalid edit saved: %v", err)
	}
}
