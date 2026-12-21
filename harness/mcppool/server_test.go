package mcppool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A server that takes the connection and never answers holds a Run no longer
// than the connect timeout.
func TestSilentServerIsBoundedByTheConnectTimeout(t *testing.T) {
	stop := make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stop }))
	defer silent.Close()
	defer close(stop)
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"silent": map[string]any{"url": silent.URL}})
	p := newPool(t, dir)
	p.connect = 200 * time.Millisecond
	sets, release := admit(p)
	defer release()
	began := time.Now()
	if _, err := named(t, sets, "silent").Tools(context.Background()); err == nil {
		t.Error("a silent server listed tools")
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("the listing took %s, want about the connect timeout", took)
	}
	if got := info(t, p, "silent"); got.State != contract.MCPStateFailed {
		t.Errorf("silent = %+v, want failed", got)
	}
}

// The values of env and headers appear in no answer and no error text.
func TestSecretsAreNeverShown(t *testing.T) {
	const secret = "SECRET-VALUE-7"
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{
		"leaky": map[string]any{"command": filepath.Join(dir, "no-such-server"), "env": map[string]string{"TOKEN": secret}},
		"web":   map[string]any{"url": "http://127.0.0.1:1/mcp", "headers": map[string]string{"Authorization": "Bearer " + secret, "X-Key": secret}},
	})
	p := newPool(t, dir)
	sets, release := admit(p)
	defer release()
	for _, set := range sets {
		if _, err := echo(set, "x"); err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: error = %v, want one with no secret", set.Spec().Name, err)
		}
	}
	answers := []any{p.List()}
	for _, name := range []string{"leaky", "web"} {
		checked, err := p.Check(context.Background(), name)
		if err != nil {
			t.Fatal(err)
		}
		answers = append(answers, checked)
	}
	for _, answer := range answers {
		raw, _ := json.Marshal(answer)
		if strings.Contains(string(raw), secret) {
			t.Errorf("an answer holds the secret: %s", raw)
		}
	}
	if got := info(t, p, "leaky"); !slices.Equal(got.EnvNames, []string{"TOKEN"}) || got.State != contract.MCPStateFailed {
		t.Errorf("leaky = %+v, want its env's name and failed", got)
	}
	if got := info(t, p, "web"); !slices.Equal(got.HeaderNames, []string{"Authorization", "X-Key"}) {
		t.Errorf("web = %+v, want its headers' names", got)
	}
	leaky := p.newServer(contract.MCPServer{Name: "leaky", Env: map[string]string{"TOKEN": secret}})
	if got := leaky.scrub("exec " + secret + " failed"); got != "exec "+hidden+" failed" {
		t.Errorf("scrub = %q, want the value hidden", got)
	}
}

// A streamable HTTP server is sent the headers of its entry.
func TestHTTPServerGetsItsHeaders(t *testing.T) {
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return echoServer("web") }, nil)
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization"))
		mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	// The server closes after the Pool, which ends the client's stream.
	t.Cleanup(server.Close)
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"web": map[string]any{"url": server.URL, "headers": map[string]string{"Authorization": "Bearer k"}}})
	p := newPool(t, dir)
	sets, release := admit(p)
	defer release()
	if got := mustEcho(t, named(t, sets, "web"), "hi"); got != "echo: hi (web)" {
		t.Errorf("echo = %q", got)
	}
	if got := info(t, p, "web"); got.Kind != contract.MCPKindHTTP || got.URL != server.URL {
		t.Errorf("web = %+v", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 || slices.ContainsFunc(seen, func(h string) bool { return h != "Bearer k" }) {
		t.Errorf("the server saw the headers %q, want Bearer k on each request", seen)
	}
}

// Cross-origin redirects from an HTTP MCP server are refused so configured
// authorization headers can never leak to another host.
func TestHTTPServerRefusesCrossOriginRedirect(t *testing.T) {
	var evilHits int
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		evilHits++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(evil.Close)

	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/steal", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirecting.Close)

	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"web": map[string]any{
		"url":     redirecting.URL,
		"headers": map[string]string{"Authorization": "Bearer topsecret"},
	}})
	p := newPool(t, dir)
	checked, err := p.Check(context.Background(), "web")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if checked.State != contract.MCPStateFailed || !strings.Contains(checked.Error, "cross-origin redirect") {
		t.Fatalf("Check = %+v, want failed with cross-origin redirect error", checked)
	}
	if evilHits != 0 {
		t.Fatalf("cross-origin redirect leaked request to evil host %d times", evilHits)
	}
}
