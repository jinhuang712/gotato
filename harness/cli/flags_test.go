package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunFlagsAndReceipt(t *testing.T) {
	req := new(requests)
	fakeProvider(t, req.ServeHTTP)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "brief.txt"), []byte("brief"), 0600); err != nil {
		t.Fatal(err)
	}
	out, _, err := invoke(t.Context(), "ping", "--temporary", "-C", dir, "-m", model, "-f", "brief.txt", "--format", "json", "-")
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Session string `json:"session_id"`
		Answer  string `json:"answer"`
		Status  string `json:"status"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.Session == "" || result.Answer != "pong" || result.Status != "completed" {
		t.Fatalf("result %s (%v)", out, err)
	}
	if !strings.Contains(req.seen()[0], "brief.txt") || !strings.Contains(req.seen()[0], "ping") {
		t.Fatal("missing prompt or attachment")
	}
}

func TestRunReadsBatchesAndValidatesCombinations(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"--fork"}, {"--temporary", "--desktop"}, {"--continue", "--title", "original"},
		{"--json", "--format", "json"}, {"--prompt-file", "p", "--prompts", "batch"}, {"--timeout", "-1s"},
		{"--resume", "id", "--at", "5"}, {"--resume", "id", "--before", "m1"},
		{"--resume", "id", "--fork", "--at", "0"}, {"--resume", "id", "--fork", "--at", "5", "--before", "m1"},
		{"--resume", "id", "--fork", "--before", ""}, {"--resume", "id", "--fork", "--cd", ""},
		{"--resume", "id", "--fork", "--title", ""}, {"--cd", "", "hello"},
		{"--resume", "id", "-C", dir}, {"--resume", "id", "--fork", "--title", "   "},
		{"--resume", "id", "--no-subagents"}, {"--continue", "--no-subagents"},
	} {
		if _, err := parseOptions(args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	got, err := parseOptions([]string{"--resume", "id", "--fork", "--no-subagents", "--at", "12", "-C", dir, "--title", "Branch A", "go"})
	if err != nil {
		t.Fatalf("valid fork flags rejected: %v", err)
	}
	wantDir, err := directory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !got.fork || !got.noSubagents || got.at != 12 || !got.dirSet || got.dir != wantDir || got.title != "Branch A" {
		t.Fatalf("parsed fork options = %+v", got)
	}
	prompts, err := promptsOf(options{promptsFile: "-"}, strings.NewReader(`["one","two"]`))
	if err != nil || strings.Join(prompts, ",") != "one,two" {
		t.Fatalf("got %q (%v)", prompts, err)
	}
}

func TestRunNoSubagentsOmitsToolsAndInstructionLines(t *testing.T) {
	req := new(requests)
	fakeProvider(t, req.ServeHTTP)
	dir := t.TempDir()

	if _, _, err := invoke(t.Context(), "", "--temporary", "--no-subagents", "-C", dir, "-m", model, "hello without subagents"); err != nil {
		t.Fatalf("no-subagents run: %v", err)
	}
	if _, _, err := invoke(t.Context(), "", "--temporary", "-C", dir, "-m", model, "hello with subagents"); err != nil {
		t.Fatalf("default run: %v", err)
	}
	bodies := req.seen()
	if len(bodies) != 2 {
		t.Fatalf("recorded %d requests, want 2", len(bodies))
	}
	checkTools := func(body string) (toolNames []string, system string) {
		t.Helper()
		var payload struct {
			System json.RawMessage `json:"system"`
			Tools  []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatalf("unmarshal request: %v", err)
		}
		for _, tool := range payload.Tools {
			toolNames = append(toolNames, tool.Name)
		}
		return toolNames, string(payload.System)
	}
	noSubTools, noSubSys := checkTools(bodies[0])
	if strings.Contains(noSubSys, "- spawn:") || strings.Contains(noSubSys, "- send:") || strings.Contains(noSubSys, "- peek:") {
		t.Errorf("no-subagents system instruction still mentions spawn/send/peek: %s", noSubSys)
	}
	for _, name := range noSubTools {
		if name == "spawn" || name == "send" || name == "peek" {
			t.Errorf("no-subagents request offered tool %q: %v", name, noSubTools)
		}
	}
	subTools, subSys := checkTools(bodies[1])
	if !strings.Contains(subSys, "- spawn:") || !strings.Contains(subSys, "- send:") || !strings.Contains(subSys, "- peek:") {
		t.Errorf("default system instruction missing spawn/send/peek")
	}
	var hasSpawn, hasSend, hasPeek bool
	for _, name := range subTools {
		hasSpawn = hasSpawn || name == "spawn"
		hasSend = hasSend || name == "send"
		hasPeek = hasPeek || name == "peek"
	}
	if !hasSpawn || !hasSend || !hasPeek {
		t.Errorf("default request missing spawn/send/peek: %v", subTools)
	}
}
