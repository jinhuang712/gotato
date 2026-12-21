package cli

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestManagementOutputContracts(t *testing.T) {
	cmd := Command{Preferences: func(string, []string) (any, error) { t.Fatal("read the user's preferences"); return nil, nil }}
	for _, tc := range []struct{ topic, format, shape string }{
		{"config get", "json", "value"},
		{"config providers sign-in", "jsonl", "object"},
		{"task list", "json", "array"},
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
	if events.IO["cursor"] != "events[-1].number" || events.IO["follow"] != false {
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
	if settings.IO["atomic"] != true || !reflect.DeepEqual(settings.IO["verify_argv"], []string{"config", "get", "KEY"}) {
		t.Errorf("edit: %v", settings.IO)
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
