package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCLIHelpIsMachineReadable(t *testing.T) {
	var out, notes bytes.Buffer
	if code := (Command{}).Execute([]string{"--help", "--json"}, strings.NewReader(""), &out, &notes); code != 0 || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), "run") {
		t.Fatalf("exit %d: %s %s", code, out.String(), notes.String())
	}
}

func TestCommandHelpUsesTheSameOperations(t *testing.T) {
	cmd := Command{}
	for _, topic := range []string{"config", "config mcp", "run", "session", "session message", "workspace", "task"} {
		var out, notes bytes.Buffer
		args := append(strings.Fields(topic), "--help", "--json")
		code := cmd.Execute(args, nil, &out, &notes)
		var m manual
		if code != 0 || json.Unmarshal(out.Bytes(), &m) != nil || m.Topic != topic || len(m.Commands) == 0 {
			t.Errorf("help for %s: %d %s %s", topic, code, &out, &notes)
		}
	}
}
