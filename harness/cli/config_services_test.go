package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func TestServiceConfigUsesDaemonRoutes(t *testing.T) {
	const catalogJSON = `{"providers":[{"id":"p","name":"P","connected":true}],"models":[{"id":"p/model","window_tokens":0}],"default_model":"p/model"}`
	const providerJSON = `{"provider":{"id":"p","name":"P","connected":true},"models":[{"id":"p/model","window_tokens":0,"shown":true}],"default_model":"p/model"}`
	const mcpJSON = `{"name":"demo","kind":"http","header_names":["Authorization"],"state":"idle","tokens":0}`
	const privateMCPJSON = `{"name":"demo","kind":"http","url":"https://example.test/mcp?token=fake-secret","header_names":["Authorization"],"state":"idle","tokens":0}`
	const privateFailureJSON = `{"name":"demo","kind":"stdio","command":"example","args":["--token","fake-secret"],"state":"failed","error":"could not run with fake-secret","tokens":0}`
	const mcpCheckJSON = `{"name":"demo","kind":"http","header_names":["Authorization"],"state":"connected","tokens":0}`
	const ceilingJSON = `{"models":[{"model":"p/model","tokens":20000,"stated":true}]}`

	provider := strings.Replace(contract.RouteProvider, "{id}", "p", 1)
	key := strings.Replace(contract.RouteProviderKey, "{id}", "p", 1)
	signIn := strings.Replace(contract.RouteProviderSignIn, "{id}", "chatgpt", 1)
	server := strings.Replace(contract.RouteMCPServer, "{id}", "demo", 1)
	check := strings.Replace(contract.RouteCheckMCPServer, "{id}", "demo", 1)

	const scenariosJSON = `{"scenarios":[{"name":"code-review","built_in":true,"model":"p/model"},{"name":"translate"}]}`
	tests := []struct {
		command, input  string
		method, path    string
		body, response  string
		output, failure string
	}{
		{command: "models list", method: "GET", path: contract.RouteCatalog, response: catalogJSON, output: `{"models":[{"id":"p/model","window_tokens":0}],"default_model":"p/model"}`},
		{command: "models list p", method: "GET", path: provider, response: providerJSON, output: providerJSON},
		{command: "models default", method: "GET", path: contract.RouteCatalog, response: catalogJSON, output: `{"default_model":"p/model"}`},
		{command: "models default p/model", method: "POST", path: contract.RouteDefaultModel, body: `{"model":"p/model"}`},
		{command: "models show p/model", method: "POST", path: contract.RouteShowModel, body: `{"model":"p/model","shown":true}`},
		{command: "models hide p/model", method: "POST", path: contract.RouteShowModel, body: `{"model":"p/model","shown":false}`},
		{command: "models soft-ceiling", method: "GET", path: contract.RouteSoftCeilings, response: ceilingJSON, output: ceilingJSON},
		{command: "models soft-ceiling --suggest", method: "GET", path: contract.RouteSoftCeilings + "?suggest=true", response: ceilingJSON, output: ceilingJSON},
		{command: "models soft-ceiling p/model 20000", method: "POST", path: contract.RouteSoftCeilings, body: `{"model":"p/model","tokens":20000}`},
		{command: "models soft-ceiling p/model 0", method: "POST", path: contract.RouteSoftCeilings, body: `{"model":"p/model","tokens":0}`},
		{command: "models soft-ceiling p/model -1", method: "POST", path: contract.RouteSoftCeilings, body: `{"model":"p/model","tokens":-1}`},
		{command: "scenarios list", method: "GET", path: contract.RouteScenarios, response: scenariosJSON, output: scenariosJSON},
		{command: "scenarios set code-review --model p/model --effort high --context fork", method: "POST", path: contract.RouteScenarios, body: `{"name":"code-review","context":"fork","model":"p/model","effort":"high"}`},
		{command: "scenarios set code-review", method: "POST", path: contract.RouteScenarios, body: `{"name":"code-review"}`},
		{command: "providers list", method: "GET", path: contract.RouteCatalog, response: catalogJSON, output: `{"providers":[{"id":"p","name":"P","connected":true}]}`},
		{command: "providers add p", method: "POST", path: contract.RouteProviders, body: `{"id":"p"}`, response: `{"id":"p","name":"P","connected":true}`, output: `{"id":"p","name":"P","connected":true}`},
		{
			command: "providers add", input: `{"name":"P","wire":"openai-responses","endpoint":"https://example.test/v1/responses","key_variable":"P_KEY","models":["model"]}`,
			method: "POST", path: contract.RouteProviders,
			body:     `{"name":"P","wire":"openai-responses","endpoint":"https://example.test/v1/responses","key_variable":"P_KEY","models":["model"]}`,
			response: `{"id":"p","name":"P","connected":false,"key_variable":"P_KEY"}`, output: `{"id":"p","name":"P","connected":false,"key_variable":"P_KEY"}`,
		},
		{command: "providers key set p", input: "fake-secret\r\n", method: "POST", path: key, body: `{"value":"fake-secret"}`},
		{command: "providers key remove p", method: "DELETE", path: key},
		{command: "providers sign-in-status chatgpt", method: "GET", path: signIn, response: `{"state":"connected"}`, output: `{"state":"connected"}`},
		{command: "mcp list", method: "GET", path: contract.RouteMCPServers, response: `{"servers":[` + privateMCPJSON + `]}`, output: `{"servers":[` + mcpJSON + `]}`},
		{
			command: "mcp put", input: `{"name":"demo","url":"https://example.test/mcp","headers":{"Authorization":"Bearer fake-secret"}}`,
			method: "POST", path: contract.RouteMCPServers,
			body: `{"name":"demo","url":"https://example.test/mcp","headers":{"Authorization":"Bearer fake-secret"}}`, response: privateMCPJSON, output: mcpJSON,
		},
		{command: "mcp remove demo", method: "DELETE", path: server},
		{command: "mcp on demo", method: "POST", path: server, body: `{"disabled":false}`, response: mcpJSON, output: mcpJSON},
		{command: "mcp off demo", method: "POST", path: server, body: `{"disabled":true}`, response: mcpJSON, output: mcpJSON},
		{command: "mcp tool on demo example", method: "POST", path: server, body: `{"tools":{"example":true}}`, response: mcpJSON, output: mcpJSON},
		{command: "mcp tool off demo example", method: "POST", path: server, body: `{"tools":{"example":false}}`, response: mcpJSON, output: mcpJSON},
		{command: "mcp check demo", method: "POST", path: check, response: mcpCheckJSON, output: mcpCheckJSON},
		{command: "mcp check demo", method: "POST", path: check, response: privateFailureJSON, failure: `MCP server "demo" failed to connect`},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tt.method || r.URL.RequestURI() != tt.path {
					t.Errorf("got %s %s, want %s %s", r.Method, r.URL.RequestURI(), tt.method, tt.path)
				}
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				checkServiceJSON(t, string(data), tt.body)
				if tt.response == "" {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = io.WriteString(w, tt.response)
			}))
			defer daemon.Close()
			c := client.New(client.Config{BaseURL: daemon.URL})
			var out bytes.Buffer
			err := serviceConfig(t.Context(), c, strings.Fields(tt.command), strings.NewReader(tt.input), &out)
			switch {
			case tt.failure == "" && err != nil:
				t.Fatal(err)
			case tt.failure != "" && (err == nil || err.Error() != tt.failure):
				t.Fatalf("got error %v, want %q", err, tt.failure)
			}
			want := tt.output
			if want == "" && tt.failure == "" {
				want = `{"ok":true}`
			}
			checkServiceJSON(t, out.String(), want)
		})
	}
}

func TestServiceConfigRejectsInvalidInputWithoutEchoingIt(t *testing.T) {
	tests := []struct{ command, input string }{
		{"models soft-ceiling p/model fake-secret", ""},
		{"providers key set p fake-secret", ""},
		{"providers key set p", "one\nfake-secret\n"},
		{"providers add", `{"fake-secret":true}`},
		{"mcp put", `{"name":"demo","env":{"TOKEN":false}} fake-secret`},
		{"mcp put", `{"name":"demo","command":"ignored"} {"env":{"TOKEN":"fake-secret"}}`},
		{"mcp put", "null"},
		{"mcp put", strings.Repeat(" ", maxServiceInputBytes) + "{}"},
		{"mcp tool toggle demo example", ""},
		{"scenarios set", ""},
		{"scenarios set code-review --bogus fake-secret", ""},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			var out bytes.Buffer
			err := serviceConfig(t.Context(), nil, strings.Fields(tt.command), strings.NewReader(tt.input), &out)
			if !errors.Is(err, ErrUsage) || strings.Contains(err.Error(), "fake-secret") || out.Len() != 0 {
				t.Errorf("want usage error without input or output, got %v and %q", err, out.String())
			}
		})
	}
}

func checkServiceJSON(t *testing.T, got, want string) {
	t.Helper()
	if want == "" && got == "" {
		return
	}
	var actual, expected any
	if json.Unmarshal([]byte(got), &actual) != nil || json.Unmarshal([]byte(want), &expected) != nil || !reflect.DeepEqual(actual, expected) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A browser sign-in can outlast the idle grace of a Daemon with no window.
func TestConfigSignInHoldsDaemonUntilConnected(t *testing.T) {
	const pending = `{"url":"https://example.test/sign-in","state":"pending"}`
	const connected = `{"state":"connected"}`
	lease := make(chan struct{})
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == contract.RouteEvents {
			w.Header().Set("Content-Type", "text/event-stream")
			close(lease)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		select {
		case <-lease:
		default:
			t.Error("sign-in started without a client lease")
		}
		if r.Method == http.MethodPost {
			_, _ = io.WriteString(w, pending)
		} else {
			_, _ = io.WriteString(w, connected)
		}
	}))
	defer daemon.Close()
	c := client.New(client.Config{BaseURL: daemon.URL})
	var out bytes.Buffer
	if err := serviceConfig(t.Context(), c, []string{"providers", "sign-in", "chatgpt"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected URL and outcome, got %q", out.String())
	}
	checkServiceJSON(t, lines[0], pending)
	checkServiceJSON(t, lines[1], connected)
}
