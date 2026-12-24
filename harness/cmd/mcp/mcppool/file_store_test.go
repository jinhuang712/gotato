package mcppool

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A file with problems names them, and the entries that are right still
// count.
func TestProblemsOfTheFile(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, map[string]any{
		"mcpServers": map[string]any{
			"good":     map[string]any{"url": "http://127.0.0.1:1/mcp"},
			"typed":    map[string]any{"type": "http", "url": "http://127.0.0.1:1/mcp"},
			"extra":    map[string]any{"command": "x", "cwd": "/"},
			"both":     map[string]any{"command": "x", "url": "http://127.0.0.1:1/mcp"},
			"neither":  map[string]any{"args": []string{"a"}},
			"bad.name": map[string]any{"command": "x"},
			"wrong":    map[string]any{"command": 1},
			"sse":      map[string]any{"type": "sse", "url": "http://127.0.0.1:1/sse"},
		},
		"other": 1,
	})
	p := newPool(t, dir)
	list := p.List()
	var names []string
	for _, s := range list.Servers {
		names = append(names, s.Name)
	}
	if want := []string{"extra", "good", "typed"}; !slices.Equal(names, want) {
		t.Errorf("servers = %v, want %v", names, want)
	}
	for _, word := range []string{`"other"`, `"cwd"`, "both", "neither", "bad.name", "wrong", "sse"} {
		if !slices.ContainsFunc(list.Problems, func(p contract.Problem) bool { return p.Path == list.Path && strings.Contains(p.Why, word) }) {
			t.Errorf("no problem names %s: %q", word, list.Problems)
		}
	}
	if len(list.Problems) != 7 {
		t.Errorf("%d problems, want 7: %q", len(list.Problems), list.Problems)
	}
	if list.Path != filepath.Join(dir, contract.MCPFile) {
		t.Errorf("path = %q", list.Path)
	}
	if sets := current(p); len(sets) != 3 {
		t.Errorf("%d ToolSets, want 3", len(sets))
	}

	if err := os.Remove(filepath.Join(dir, contract.MCPFile)); err != nil {
		t.Fatal(err)
	}
	if list := p.List(); len(list.Servers) != 0 || len(list.Problems) != 0 {
		t.Errorf("no file = %+v, want nothing", list)
	}
}

// A file that cannot be told apart, as in the middle of an edit, leaves the
// servers as they are, with their processes, and the list says why.
func TestABrokenFileKeepsTheServers(t *testing.T) {
	for name, text := range map[string]string{
		"does not parse":     `{"mcpServers": {`,
		"servers are a list": `{"mcpServers": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
			writeServers(t, dir, map[string]any{"fix": stdio("a", log)})
			p := newPool(t, dir)
			sets, release := admit(p)
			mustEcho(t, named(t, sets, "fix"), "1")
			release()
			writeText(t, dir, text)
			sets, release = admit(p)
			defer release()
			mustEcho(t, named(t, sets, "fix"), "2")
			if got := lines(t, log, "start"); got != 1 {
				t.Errorf("the server started %d times, want 1", got)
			}
			if list := p.List(); len(list.Servers) != 1 || len(list.Problems) != 1 {
				t.Errorf("list = %+v, want the server and one problem", list)
			}
			if _, err := p.Check(t.Context(), "fix"); !errors.Is(err, ErrInvalid) {
				t.Errorf("Check = %v, want the file refused", err)
			}
		})
	}
}

// TestCredentialsInPublicServerFields checks that warnings preserve usable entries and omit values.
func TestCredentialsInPublicServerFields(t *testing.T) {
	const secret = "test-credential-value"
	const token = "ghp_" + secret
	for _, tc := range []struct {
		name string
		url  string
		args []string
		want []string
	}{
		{name: "url password", url: "https://user:" + secret + "@example.test/mcp", want: []string{"url userinfo"}},
		{name: "url username", url: "https://" + secret + "@example.test/mcp", want: []string{"url userinfo"}},
		{
			name: "query name and value",
			url:  "https://example.test/mcp?z=" + token + "&api_key=" + secret + "&api_key=another-" + secret,
			want: []string{`url query parameter "api_key"`, `url query parameter "z"`},
		},
		{name: "token as query name", url: "https://example.test/mcp?" + token + "=sk-" + secret, want: []string{"url query parameter"}},
		{name: "value in query name", url: "https://example.test/mcp?" + secret + "_token=" + secret, want: []string{"url query parameter"}},
		{name: "flag assignment", args: []string{"--api-key=" + secret}, want: []string{`args flag "--api-key"`}},
		{name: "flag pair", args: []string{"--token", secret}, want: []string{`args flag "--token"`}},
		{name: "flag pair with token prefix", args: []string{"--token", token}, want: []string{`args flag "--token"`}},
		{name: "short flag assignment", args: []string{"-H=aUtHoRiZaTiOn: Bearer " + secret}, want: []string{`args flag "-H"`}},
		{name: "header pair", args: []string{"-H", "Authorization: Bearer " + secret}, want: []string{`args flag "-H"`}},
		{name: "long header flag", args: []string{"--header", "X-API-Key: " + secret}, want: []string{`args flag "--header"`}},
		{name: "credential in flag name", args: []string{"--prefix:" + secret + "_token", "another-" + secret}, want: []string{"args flag"}},
		{name: "bare token", args: []string{token, token}, want: []string{"args"}},
		{name: "assigned token", args: []string{"--custom=" + token}, want: []string{"args"}},
		{
			name: "url in args",
			args: []string{"https://" + secret + "@example.test/mcp?access-token=" + secret},
			want: []string{"args url userinfo", `args url query parameter "access-token"`},
		},
		{
			name: "url as flag value",
			args: []string{"--auth", "https://" + secret + "@example.test/mcp"},
			want: []string{`args flag "--auth"`, "args url userinfo"},
		},
		{name: "normal command", args: []string{"-y", "@modelcontextprotocol/server-filesystem", "/Users/me/Documents"}},
		{name: "normal query", url: "https://example.test/mcp?version=2&sort_key=name&api_key="},
		{
			name: "url placeholders",
			url:  "https://example.test/mcp?api_key=$MCP_API_KEY&client-secret=${MCP_CLIENT_SECRET}",
		},
		{
			name: "arg placeholders",
			args: []string{"--api-key=$MCP_API_KEY", "--token", "${MCP_TOKEN}", "-H", "Authorization: Bearer $MCP_TOKEN",
				"--header=X-Api-Key: ${MCP_API_KEY}", "--password", "--version", "Bearer ${MCP_TOKEN}"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			entry := map[string]any{"url": tc.url}
			exposure, moveTo := "url", "headers"
			if tc.url == "" {
				entry = map[string]any{"command": "npx", "args": tc.args}
				exposure, moveTo = "args", "env"
			}
			writeRaw(t, dir, map[string]any{"mcpServers": map[string]any{"example": entry}})
			p := newPool(t, dir)
			list := p.List()
			if len(list.Servers) != 1 || list.Servers[0].Name != "example" {
				t.Fatal("entry with warnings did not load")
			}
			if s := list.Servers[0]; s.URL != tc.url || !slices.Equal(s.Args, tc.args) {
				t.Fatal("the warning changed the server's URL or arguments")
			}
			if sets := current(p); len(sets) != 1 {
				t.Fatalf("got %d live ToolSets, want 1", len(sets))
			}
			for _, warning := range list.Problems {
				if strings.Contains(warning.String(), secret) {
					t.Fatal("warning contains a credential value")
				}
			}
			if len(list.Problems) != len(tc.want) {
				t.Fatalf("warnings = %q, want %d", list.Problems, len(tc.want))
			}
			for i, where := range tc.want {
				warning := list.Problems[i].Why
				for _, phrase := range []string{`server "example"`, where, "show " + exposure + " as written", "to " + moveTo} {
					if !strings.Contains(warning, phrase) {
						t.Errorf("warning %q should mention %q", warning, phrase)
					}
				}
			}
		})
	}
}
