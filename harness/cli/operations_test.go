package cli

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestManagementOutputContracts(t *testing.T) {
	cmd := Command{Preferences: func(string, []string) (any, error) { t.Fatal("read the user's preferences"); return nil, nil }}
	for _, tc := range []struct{ topic, format, shape string }{
		{"config get", "json", "value"},
		{"config providers sign-in", "jsonl", "object"},
		{"task list", "json", "array"},
		{"schedule list", "json", "array"},
		{"session history", "json", "object"},
		{"session events", "json", "object"},
	} {
		m := cmd.manual(tc.topic)
		var stdout struct{ Type, Default string }
		raw, err := json.Marshal(m.IO["stdout"])
		if err != nil || json.Unmarshal(raw, &stdout) != nil || stdout.Type != tc.shape || stdout.Default != tc.format {
			t.Errorf("%s: %v", tc.topic, stdout)
		}
	}
	events := cmd.manual("session events")
	if events.IO["cursor"] != "events[-1].number" || !says(events.IO["follow"], false) {
		t.Errorf("event page: %v", events.IO)
	}
	if len(events.Options) != 2 || events.Options[1].Default != 100 || events.Options[1].Minimum == nil || *events.Options[1].Minimum != 1 {
		t.Fatalf("event options: %+v", events.Options)
	}
	fork := cmd.manual("session fork")
	if len(fork.Options) != 4 || fork.Options[0].Name != "--at" || fork.Options[0].Default != nil || fork.Options[0].Minimum == nil || *fork.Options[0].Minimum != 1 {
		t.Fatalf("fork options: %+v", fork.Options)
	}
	settings := cmd.manual("config set")
	if !says(settings.IO["atomic"], true) || !reflect.DeepEqual(settings.IO["verify_argv"], []string{"config", "get", "KEY"}) {
		t.Errorf("edit: %v", settings.IO)
	}
}

func TestPauseAndResumeAreDiscoverable(t *testing.T) {
	cmd := Command{}
	for _, action := range []string{"pause", "resume"} {
		m := cmd.manual("session " + action)
		if len(m.Commands) != 1 || m.Usage != "gotato session "+action+" ID" || len(m.Options) != 0 {
			t.Fatalf("%s: %+v", action, m)
		}
		if want := []argument{{Name: "ID", Type: "string", Count: "1"}}; !reflect.DeepEqual(m.Arguments, want) {
			t.Errorf("%s arguments: %+v", action, m.Arguments)
		}
		if m.IO["effect"] != action || m.IO["stdin"] != "none" || !reflect.DeepEqual(m.IO["verify_argv"], []string{"session", "show", "ID"}) {
			t.Errorf("%s: %v", action, m.IO)
		}
	}
	if note := cmd.manual("session resume").Notes; !strings.Contains(note, "gotato --resume ID") {
		t.Errorf("resume does not point a new prompt to --resume: %q", note)
	}
	stdout, ok := cmd.manual("session show").IO["stdout"].(map[string]any)
	optional, _ := stdout["optional"].([]string)
	if !ok || !slices.Contains(optional, "pause") {
		t.Errorf("session show output: %v", stdout)
	}
}

func TestOperationArguments(t *testing.T) {
	cmd := Command{}
	for _, tc := range []struct {
		topic string
		want  []argument
	}{
		{"config models default", []argument{{Name: "MODEL", Count: "?", Type: "string"}}},
		{"session message", []argument{{Name: "ID", Type: "string", Count: "1"}, {Name: "TEXT", Type: "text", Count: "*"}}},
		{"config providers key", []argument{{Name: "ACTION", Type: "string", Count: "1", Choices: []string{"set", "remove"}}, {Name: "PROVIDER", Type: "string", Count: "1"}}},
	} {
		got := cmd.manual(tc.topic).Arguments
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v", tc.topic, got)
		}
	}
}
