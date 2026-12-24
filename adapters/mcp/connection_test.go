package mcp_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gmcp "github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// publicText is what the model reads of a failed call.
func publicText(t *testing.T, err error) string {
	t.Helper()
	public, ok := errors.AsType[core.PublicError](err)
	if !ok {
		t.Fatalf("err = %v, want a PublicError", err)
	}
	return public.Public()
}

// A server that takes a call and goes away before it answers may have run it.
// The model must not read that nothing ran, or it sends the write again.
func TestACallThatMayHaveRunIsNotCalledUnsent(t *testing.T) {
	t.Parallel()
	server := newServer()
	inner := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte(`"tools/call"`)) {
			// The server has the call, and dies before it says so.
			panic(http.ErrAbortHandler)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { httpServer.CloseClientConnections(); httpServer.Close() })
	set := newSet(t, gmcp.StreamableHTTP(httpServer.URL))
	tools, err := set.Tools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, err = toolNamed(t, tools, "echo").Execute(t.Context(), models.ToolUse{Arguments: []byte(`{}`)}, nil)
	if text := publicText(t, err); strings.Contains(text, "did not take") || !strings.Contains(text, "may have run") {
		t.Fatalf("public text = %q, want it to say the call may have run", text)
	}
}

// A server that answers a call with a protocol error says why, and the model
// reads it: it can mend its arguments. Unless the server refused the call, it may
// have run, and the model reads that too, since it may send the call again.
func TestTheModelReadsWhyAServerFailedACall(t *testing.T) {
	t.Parallel()
	const why = "missing field path"
	server := sdk.NewServer(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
	for name, code := range map[string]int64{"strict": jsonrpc.CodeInvalidParams, "broken": jsonrpc.CodeInternalError, "own": 7} {
		server.AddTool(&sdk.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
			func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				return nil, &jsonrpc.Error{Code: code, Message: why + strings.Repeat(" and more", 100)}
			})
	}
	inner := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	httpServer := httptest.NewServer(inner)
	t.Cleanup(func() { httpServer.CloseClientConnections(); httpServer.Close() })
	for name, transport := range map[string]gmcp.Transport{"in memory": inMemory(t, server), "http": gmcp.StreamableHTTP(httpServer.URL)} {
		tools, err := newSet(t, transport).Tools(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for tool, mayHaveRun := range map[string]bool{"strict": false, "broken": true, "own": true} {
			_, err = toolNamed(t, tools, tool).Execute(t.Context(), models.ToolUse{Arguments: []byte(`{}`)}, nil)
			text := publicText(t, err)
			if !strings.Contains(text, why) || strings.Contains(text, "may have run") != mayHaveRun || len(text) > 300 {
				t.Errorf("%s, %s: public text = %q, want the server's words, cut, and that it may have run: %v", name, tool, text, mayHaveRun)
			}
		}
	}
}

// An HTTP status is no answer of the server's to the call, and the SDK's words
// for it name the address: the model reads neither.
func TestARefusedPostIsNotQuoted(t *testing.T) {
	t.Parallel()
	server := newServer()
	inner := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte(`"tools/call"`)) {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { httpServer.CloseClientConnections(); httpServer.Close() })
	tools, err := newSet(t, gmcp.StreamableHTTP(httpServer.URL)).Tools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, err = toolNamed(t, tools, "echo").Execute(t.Context(), models.ToolUse{Arguments: []byte(`{}`)}, nil)
	if text := publicText(t, err); !strings.HasSuffix(text, "the call failed, and it may have run") {
		t.Fatalf("public text = %q", text)
	}
}

// A tool is known by the server's name for it. Two of them renamed to one name
// do not stand for each other.
func TestARenamedToolIsNotTakenForAnother(t *testing.T) {
	t.Parallel()
	server := sdk.NewServer(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
	ran := make(chan string, 1)
	add := func(name string, reads bool) {
		server.AddTool(&sdk.Tool{Name: name, Annotations: &sdk.ToolAnnotations{ReadOnlyHint: reads}, InputSchema: map[string]any{"type": "object"}},
			func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				ran <- name
				return textResult(name), nil
			})
	}
	add("foo", true)
	set := newSet(t, inMemory(t, server), gmcp.WithToolRename(func(string) string { return "x" }))
	tools, err := set.Tools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// The server now lists bar first, still one that reads, and foo writes.
	gen := set.ListGen()
	add("bar", true)
	waitForChange(t, set, gen)
	gen = set.ListGen()
	add("foo", false)
	waitForChange(t, set, gen)
	_, err = toolNamed(t, tools, "x").Execute(t.Context(), models.ToolUse{Arguments: []byte(`{}`)}, nil)
	select {
	case name := <-ran:
		t.Fatalf("the server ran %s, which writes now and was listed as one that reads", name)
	default:
	}
	if err == nil || !strings.Contains(publicText(t, err), "changed") {
		t.Fatalf("err = %v, want a refusal that says the tool changed", err)
	}
}

// slowConnection is a connection that connects and closes only when it is let.
type slowConnection struct {
	sdk.Transport

	connecting, connect, closing, closed chan struct{}
}

func (s *slowConnection) Connect(ctx context.Context) (sdk.Connection, error) {
	close(s.connecting)
	<-s.connect
	conn, err := s.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &slowClose{Connection: conn, from: s}, nil
}

type slowClose struct {
	sdk.Connection

	from *slowConnection
}

func (c *slowClose) Close() error {
	close(c.from.closing)
	<-c.from.closed
	return c.Connection.Close()
}

// A connect that ends after Close is ended without holding up the ToolSet: the
// end of a subprocess can take seconds.
func TestAConnectAfterCloseEndsOutsideTheLock(t *testing.T) {
	t.Parallel()
	slow := &slowConnection{connecting: make(chan struct{}), connect: make(chan struct{}), closing: make(chan struct{}), closed: make(chan struct{})}
	server := inMemory(t, newServer())
	set := newSet(t, func() sdk.Transport {
		slow.Transport = server()
		return slow
	})
	done := make(chan error, 1)
	go func() {
		_, err := set.Tools(context.Background())
		done <- err
	}()
	<-slow.connecting
	if err := set.Close(); err != nil {
		t.Fatal(err)
	}
	close(slow.connect)
	<-slow.closing
	asked := make(chan int, 1)
	go func() { asked <- set.PID() }()
	select {
	case <-asked:
	case <-time.After(testkit.HangLimit):
		t.Error("the ToolSet stood still while the connection closed")
	}
	close(slow.closed)
	if err := <-done; err == nil || err.Error() != "ToolSet is closed" {
		t.Fatalf("the listing = %v, want the ToolSet to be closed", err)
	}
}

// A nil option is skipped, as in the module's other constructors.
func TestANilHTTPOptionIsSkipped(t *testing.T) {
	t.Parallel()
	if gmcp.StreamableHTTP("http://127.0.0.1:0", nil) == nil {
		t.Fatal("no transport")
	}
}
