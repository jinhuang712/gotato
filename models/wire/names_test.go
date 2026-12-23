package wire

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestFunctionNamesStayReadable(t *testing.T) {
	cases := map[string]string{
		"spawn_task":  "spawn_task",
		"read":        "read",
		"demo.echo":   "demo_echo",
		"fs/read-all": "fs_read-all",
	}
	for id, want := range cases {
		if got := providerFunctionName(id); got != want {
			t.Fatalf("providerFunctionName(%q) = %q, want %q", id, got, want)
		}
	}
	long := strings.Repeat("x", 100)
	if got := providerFunctionName(long); len(got) != maxFunctionName || !strings.HasPrefix(got, "xxxx") {
		t.Fatalf("long name = %q (%d)", got, len(got))
	}
	if got := providerFunctionName(""); got == "" || len(got) > maxFunctionName {
		t.Fatalf("empty id name = %q", got)
	}
}

func TestToolNamesResolveCollisions(t *testing.T) {
	names, err := newToolNames(models.ModelRequest{Tools: []models.ToolSpec{{ID: "a_b"}, {ID: "a.b"}}})
	if err != nil {
		t.Fatal(err)
	}
	a, b := names.of("a_b"), names.of("a.b")
	if a != "a_b" {
		t.Fatalf("first = %q", a)
	}
	if b == a || !strings.HasPrefix(b, "a_b_") || len(b) > maxFunctionName {
		t.Fatalf("colliding id got %q", b)
	}
	if names.toolID(a) != "a_b" || names.toolID(b) != "a.b" {
		t.Fatalf("reverse map = %v", names.ids)
	}
}

// A Tool ID that providers accept goes out unchanged even when another ID
// rewrites to the same name: the rewritten ID takes the hash. Tools are sorted
// by ID and '.' sorts before '_', so a.b used to claim a_b first, and the
// chat and Responses adapters named the history's calls before the Tools.
func TestAcceptedToolIDsKeepTheirNamesInACollision(t *testing.T) {
	call := models.AssistantMessage("")
	call.ToolCalls = []models.ToolCall{{ID: "call_1", ToolID: "a.b", Arguments: []byte(`{}`)}}
	result := models.Message{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "call_1", Status: models.ToolResultStatusOK}}
	requests := map[string]models.ModelRequest{
		"tools only": {
			Messages: []models.Message{models.UserMessage("go")},
			Tools:    []models.ToolSpec{{ID: "a.b"}, {ID: "a_b"}},
		},
		"history first": {
			Messages: []models.Message{models.UserMessage("go"), call, result},
			Tools:    []models.ToolSpec{{ID: "a.b"}, {ID: "a_b"}},
		},
	}
	for _, api := range wireAPIs {
		for label, request := range requests {
			_, names, err := wireEncoders[api](modelOf(models.ModelFacts{}), request)
			if err != nil {
				t.Fatalf("%s, %s: %v", api, label, err)
			}
			if id := names.toolID("a_b"); id != "a_b" {
				t.Errorf("%s, %s: the name a_b belongs to %q, want a_b", api, label, id)
			}
			hashed := names.of("a.b")
			if !strings.HasPrefix(hashed, "a_b_") || !plainFunctionName(hashed) {
				t.Errorf("%s, %s: a.b goes out as %q, want a_b_ plus a hash", api, label, hashed)
			}
		}
	}
}

func TestFunctionNamesStayReadableWhenProvidersAcceptThem(t *testing.T) {
	long := strings.Repeat("a", 65)
	cases := []struct {
		id      string
		encoded bool
	}{
		{"bash", false},
		{"read_file", false},
		{"spawn-worker2", false},
		{"demo.echo", true},
		{"fs/read", true},
		{"gotato_bash", false},
		{long, true},
	}
	seen := map[string]string{}
	for _, tc := range cases {
		name := providerFunctionName(tc.id)
		if got := name != tc.id; got != tc.encoded {
			t.Errorf("providerFunctionName(%q) = %q; encoded %v, want %v", tc.id, name, got, tc.encoded)
		}
		if !plainFunctionName(name) {
			t.Errorf("providerFunctionName(%q) = %q is not a valid function name", tc.id, name)
		}
		if other, dup := seen[name]; dup {
			t.Errorf("%q and %q share the wire name %q", other, tc.id, name)
		}
		seen[name] = tc.id
	}
}
