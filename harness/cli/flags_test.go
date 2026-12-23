package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/internal/folder"
)

func TestRunFlagsAndReceipt(t *testing.T) {
	req := new(requests)
	fakeProvider(t, req.ServeHTTP)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "brief.txt"), []byte("brief"), 0o600); err != nil {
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
	wantDir, err := folder.Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !got.fork || !got.noSubagents || got.at != 12 || !got.dirSet || got.dir != wantDir || got.title != "Branch A" {
		t.Fatalf("parsed fork options = %+v", got)
	}
	prompts, err := promptsOf(&options{promptsFile: "-"}, strings.NewReader(`["one","two"]`))
	if err != nil || strings.Join(prompts, ",") != "one,two" {
		t.Fatalf("got %q (%v)", prompts, err)
	}
}

// Both Sessions declare the same tools, none of them Gotato's own behind call.
// Only the one with subagents is told of spawn, send, peek and control, and how to
// collaborate.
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
			System []struct {
				Text string `json:"text"`
			} `json:"system"`
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatalf("unmarshal request: %v", err)
		}
		for _, tool := range payload.Tools {
			toolNames = append(toolNames, tool.Name)
		}
		for _, part := range payload.System {
			system += part.Text
		}
		return toolNames, system
	}
	for i, subagents := range []bool{false, true} {
		tools, system := checkTools(bodies[i])
		slices.Sort(tools)
		if want := []string{"bash", "call", "edit", "pick", "read", "view", "write"}; !slices.Equal(tools, want) {
			t.Errorf("subagents %v: the request declares %v, want %v", subagents, tools, want)
		}
		if got := strings.Contains(system, "<collaboration>"); got != subagents {
			t.Errorf("subagents %v: the instruction says how to collaborate: %v", subagents, got)
		}
		for _, tool := range []string{"spawn", "send", "peek", "control"} {
			if strings.Contains(system, "- "+tool+":") {
				t.Errorf("subagents %v: the instruction lists %s as a declared tool: %s", subagents, tool, system)
			}
			if !subagents && strings.Contains(system, tool) {
				t.Errorf("the instruction without subagents speaks of %s: %s", tool, system)
			}
			want := 0
			if subagents {
				want = 1
			}
			// The definition is JSON inside the JSON string of a message.
			if got := strings.Count(bodies[i], `{\"name\":\"`+tool+`\"`); got != want {
				t.Errorf("subagents %v: the request defines %s %d times, want %d", subagents, tool, got, want)
			}
		}
	}
}
