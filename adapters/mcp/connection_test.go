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
	"github.com/jinhuang712/gotato/models"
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
	case <-time.After(time.Second):
		t.Error("the ToolSet stood still while the connection closed")
	}
	close(slow.closed)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "closed") {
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
