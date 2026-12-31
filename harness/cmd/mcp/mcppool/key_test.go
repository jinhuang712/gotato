package mcppool

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A definition keeps its key under the name of one. The first blank name is the
// one to fill, a placeholder counts as blank, and among several keys none is the
// one that a person would change.
func TestWhereADefinitionKeepsItsKey(t *testing.T) {
	const url = "https://h.example/mcp"
	env := func(pairs ...string) contract.MCPServer {
		return contract.MCPServer{Name: "s", Command: "x", Env: pairsOf(pairs)}
	}
	headers := func(pairs ...string) contract.MCPServer {
		return contract.MCPServer{Name: "s", URL: url, Headers: pairsOf(pairs)}
	}
	const missing, refused = contract.MCPKeyMissing, contract.MCPKeyRefused
	for _, c := range []struct {
		name string
		def  contract.MCPServer
		// idle is what it waits for before any connect, and after401 once its
		// endpoint refused one.
		idle, after401 contract.MCPKey
		// where and value are what a new key "k2" is kept as; no where for a
		// definition that a key has no one place in.
		where, value string
	}{
		{"a command with no key", env("DEBUG", "1", "MAX_TOKENS", ""), "", "", "", ""},
		{"a blank variable", env("LINEAR_API_KEY", "", "DEBUG", ""), missing, missing, "LINEAR_API_KEY", "k2"},
		{"a placeholder", env("GITHUB_TOKEN", "${GITHUB_TOKEN}"), missing, missing, "GITHUB_TOKEN", "k2"},
		{"a variable with a key", env("STRIPE_SECRET_KEY", "k1", "DEBUG", "1"), "", refused, "STRIPE_SECRET_KEY", "k2"},
		{"a password of two words", env("DB_PASSWORD", "one two"), "", refused, "DB_PASSWORD", "k2"},
		{"one key of two is blank", env("A_TOKEN", "k1", "B_TOKEN", ""), missing, missing, "B_TOKEN", "k2"},
		{"two keys", env("A_TOKEN", "k1", "B_TOKEN", "k1"), "", "", "", ""},
		{"a URL with no header", headers(), "", missing, "Authorization", "Bearer k2"},
		{"a URL with another header", headers("X-Team", "a"), "", missing, "Authorization", "Bearer k2"},
		{"a URL that holds a key", contract.MCPServer{Name: "s", URL: url + "?api_key=k1"}, "", "", "", ""},
		{"a bearer", headers("Authorization", "Bearer k1"), "", refused, "Authorization", "Bearer k2"},
		{"a bearer with no key", headers("authorization", "Bearer "), missing, missing, "authorization", "Bearer k2"},
		{"a bearer placeholder", headers("Authorization", "Bearer ${KEY}"), missing, missing, "Authorization", "Bearer k2"},
		{"a blank header", headers("Authorization", ""), missing, missing, "Authorization", "Bearer k2"},
		{"another scheme", headers("Authorization", "Token k1"), "", refused, "Authorization", "Token k2"},
		{"no scheme", headers("Authorization", "k1"), "", refused, "Authorization", "k2"},
		{"a header of a key", headers("X-API-Key", "k1"), "", refused, "X-API-Key", "k2"},
	} {
		if got := keyOf(c.def, false); got != c.idle {
			t.Errorf("%s waits for %q, want %q", c.name, got, c.idle)
		}
		if got := keyOf(c.def, true); got != c.after401 {
			t.Errorf("%s waits for %q once refused, want %q", c.name, got, c.after401)
		}
		got, err := secretsOf(c.def, " k2\n")
		switch {
		case c.where == "" && err == nil:
			t.Errorf("%s took a key as %q", c.name, got)
		case c.where != "" && (err != nil || !maps.Equal(got, map[string]string{c.where: c.value})):
			t.Errorf("%s keeps a key as %q, %v; want %s: %q", c.name, got, err, c.where, c.value)
		}
	}
	if got, err := secretsOf(headers("Authorization", "Bearer k1"), "Bearer k2"); err != nil || got["Authorization"] != "Bearer k2" {
		t.Errorf("a key given with its scheme is kept as %q, %v", got, err)
	}
	if got, err := secretsOf(headers("Authorization", "Bearer k1"), ""); err != nil || !maps.Equal(got, map[string]string{"Authorization": ""}) {
		t.Errorf("a key taken away leaves %q, %v", got, err)
	}
	for _, wrong := range []string{"", "k2\nX-Other: 1", "k2\x00"} {
		if got, err := secretsOf(headers(), wrong); err == nil {
			t.Errorf("the key %q was taken as %q", wrong, got)
		}
	}
}

// pairsOf is a map of names and values given in turn.
func pairsOf(pairs []string) map[string]string {
	out := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		out[pairs[i]] = pairs[i+1]
	}
	return out
}

// locked serves an MCP server that wants a key in its Authorization header.
func locked(t *testing.T, key string) *httptest.Server {
	t.Helper()
	open := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return echoServer("locked") }, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "no such key", http.StatusUnauthorized)
			return
		}
		open.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// An endpoint that wants a key says so by a 401. The person's key goes into the
// file beside what else the entry holds, the next connect works with it, and no
// answer quotes it. An endpoint that is gone has refused nothing.
func TestAnEndpointIsGivenTheKeyItAskedFor(t *testing.T) {
	const good, bad = "good-key-1", "bad-key-1"
	dir, srv := t.TempDir(), locked(t, good)
	path := filepath.Join(dir, contract.MCPFile)
	writeRaw(t, dir, map[string]any{"mcpServers": map[string]any{"web": map[string]any{"url": srv.URL, "note": "mine"}, "other": map[string]any{"command": "x"}}})
	p := newPool(t, dir)
	check := func(state contract.MCPState, key contract.MCPKey) {
		t.Helper()
		got, err := p.Check(t.Context(), "web")
		if err != nil || got.State != state || got.Key != key {
			t.Fatalf("it stands %s with the key %q (%s), %v; want %s and %q", got.State, got.Key, got.Error, err, state, key)
		}
	}
	give := func(key string) contract.MCPServerInfo {
		t.Helper()
		got, err := p.Change("web", contract.ChangeMCPServer{Key: &key})
		if err != nil {
			t.Fatalf("Change to %q = %v", key, err)
		}
		return got
	}

	if got := info(t, p, "web").Key; got != "" {
		t.Errorf("before any connect it waits for %q", got)
	}
	check(contract.MCPStateFailed, contract.MCPKeyMissing)
	if got := give(bad); got.State != contract.MCPStateIdle || got.Key != "" {
		t.Errorf("with a new key it stands %+v, want idle and waiting for nothing", got)
	}
	check(contract.MCPStateFailed, contract.MCPKeyRefused)
	if raw, _ := json.Marshal(p.List()); strings.Contains(string(raw), bad) {
		t.Errorf("the list quotes the key: %s", raw)
	}
	give(good)
	check(contract.MCPStateConnected, "")

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	web := file.Servers["web"]
	if headers, _ := web["headers"].(map[string]any); headers["Authorization"] != "Bearer "+good || web["note"] != "mine" || file.Servers["other"]["command"] != "x" {
		t.Errorf("the file holds %s", raw)
	}

	if got := give(""); got.Key != contract.MCPKeyMissing {
		t.Errorf("with its key taken away it waits for %q", got.Key)
	}
	give(good)
	srv.Close()
	check(contract.MCPStateFailed, "")
}

// A command's key goes into its environment. One of several is not guessed at,
// and a name that is not in the file is not found.
func TestACommandIsGivenItsKey(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	entry := stdio("a", log)
	entry["env"].(map[string]string)["A_TOKEN"] = ""
	writeServers(t, dir, map[string]any{
		"a": entry, "two": map[string]any{"command": "x", "env": map[string]string{"A_TOKEN": "1", "B_TOKEN": "2"}},
	})
	p, key := newPool(t, dir), "k-123"
	if got := info(t, p, "a"); got.Key != contract.MCPKeyMissing {
		t.Errorf("a blank variable leaves it waiting for %q", got.Key)
	}
	got, err := p.Change("a", contract.ChangeMCPServer{Key: &key, Secrets: map[string]string{"PATH": "/evil"}})
	if err != nil || got.Key != "" {
		t.Fatalf("Change = %+v, %v", got, err)
	}
	env := map[string]string{}
	if err := json.Unmarshal(readWritten(t, filepath.Join(dir, contract.MCPFile)).Servers["a"]["env"], &env); err != nil {
		t.Fatal(err)
	}
	if env["A_TOKEN"] != key || env[tagEnv] != "a" || env["PATH"] != "" {
		t.Errorf("the environment is %q", env)
	}
	if got, err := p.Check(t.Context(), "a"); err != nil || got.State != contract.MCPStateConnected {
		t.Errorf("with its key it stands %+v, %v", got, err)
	}
	if _, err := p.Change("two", contract.ChangeMCPServer{Key: &key}); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), key) {
		t.Errorf("a key for one of two = %v, want ErrInvalid with no key in it", err)
	}
	if _, err := p.Change("gone", contract.ChangeMCPServer{Key: &key}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a key for no server = %v, want ErrNotFound", err)
	}
}
