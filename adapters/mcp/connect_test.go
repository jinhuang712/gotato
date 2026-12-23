package mcp_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gmcp "github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestACanceledContextEndsTheCall(t *testing.T) {
	server := sdk.NewServer(&sdk.Implementation{Name: "slow", Version: "1"}, nil)
	entered := make(chan struct{})
	server.AddTool(&sdk.Tool{Name: "hang", InputSchema: map[string]any{"type": "object"}},
		func(ctx context.Context, _ *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			close(entered)
			<-ctx.Done()
			return nil, ctx.Err()
		})
	set := newSet(t, inMemory(t, server))
	tools, err := set.Tools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := tools[0].Execute(ctx, models.ToolUse{Arguments: []byte(`{}`)}, nil)
		done <- err
	}()
	<-entered
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the canceled call returned no error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not end the call")
	}
}

func TestAServerThatIsDownIsSkippedWithAWarning(t *testing.T) {
	t.Parallel()
	dead := httptest.NewServer(http.NotFoundHandler())
	endpoint := dead.URL
	dead.Close()
	down := newSet(t, gmcp.StreamableHTTP(endpoint), gmcp.WithDescription("CRM"))
	good, err := gmcp.NewToolSet("mail", inMemory(t, newServer()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = good.Close() })

	model := testkit.NewFakeModel(testkit.Text("done"))
	session, err := core.NewSession(context.Background(), core.WithModel(model), core.WithToolSet(down), core.WithToolSet(good))
	if err != nil {
		t.Fatalf("a server that is down failed NewSession: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	recorder := testkit.RecordEvents(session)
	if _, err := session.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	var stages []string
	for _, event := range recorder.OfKind(core.EventKindExtensionFailed) {
		stages = append(stages, event.(core.ExtensionFailed).Stage)
	}
	if !slices.Equal(stages, []string{"toolset:crm"}) {
		t.Fatalf("warnings = %v", stages)
	}
	request := model.Requests()[0]
	var search models.ToolSpec
	for _, spec := range request.Tools {
		if spec.ID == models.PickToolName {
			search = spec
		}
	}
	if !strings.Contains(search.Description, "crm — CRM (unavailable now; no tools)") || !strings.Contains(search.Description, "mail.get_order") {
		t.Fatalf("catalog:\n%s", search.Description)
	}
}

func TestOneConnectionServesManySessions(t *testing.T) {
	connects := 0
	server := newServer()
	base := inMemory(t, server)
	set := newSet(t, func() sdk.Transport { connects++; return base() })
	for range 3 {
		session, err := core.NewSession(context.Background(), core.WithModel(testkit.NewFakeModel(testkit.Text("x"))), core.WithToolSet(set))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := session.Prompt(context.Background(), models.UserMessage("go")); err != nil {
			t.Fatal(err)
		}
		_ = session.Close(context.Background())
	}
	if connects != 1 {
		t.Fatalf("connections = %d, want 1 shared by every Session", connects)
	}
}

// silentServer accepts connections and never answers them.
func silentServer(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, conn)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		mu.Lock()
		for _, conn := range held {
			_ = conn.Close()
		}
		mu.Unlock()
	})
	return "http://" + listener.Addr().String()
}

// A server that accepts the connection and never answers must not stall the
// ToolSet: the connect is bounded, a second caller waits only as long as its
// own context, and Close does not wait for the connect.
func TestASilentServerDoesNotStallTheToolSet(t *testing.T) {
	t.Parallel()
	set := newSet(t, gmcp.StreamableHTTP(silentServer(t)), gmcp.WithConnectTimeout(300*time.Millisecond))

	first := make(chan error, 1)
	go func() {
		_, err := set.Tools(context.Background())
		first <- err
	}()
	time.Sleep(50 * time.Millisecond) // the first call is connecting

	began := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	_, err := set.Tools(ctx)
	cancel()
	if err == nil || time.Since(began) > 250*time.Millisecond {
		t.Fatalf("a second caller returned %v after %v; want its own context to end the wait", err, time.Since(began))
	}

	closed := make(chan struct{})
	go func() { _ = set.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(250 * time.Millisecond):
		t.Fatal("Close waited for the connect")
	}

	select {
	case err := <-first:
		if err == nil {
			t.Fatal("the first call succeeded against a silent server")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the connect was not bounded")
	}
}

// With no option the connect has a default bound.
func TestTheDefaultConnectBoundEndsASilentConnect(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("waits for the default bound")
	}
	set := newSet(t, gmcp.StreamableHTTP(silentServer(t)))
	began := time.Now()
	_, err := set.Tools(context.Background())
	if err == nil || time.Since(began) > 15*time.Second {
		t.Fatalf("err = %v after %v; want the default bound (10 s) to end it", err, time.Since(began))
	}
}

// The description of a ToolSet is what the server said at its first connect.
// A server that restarts with other instructions does not change it, since a
// changing description is a different prompt prefix between Turns.
func TestTheDescriptionIsStableAcrossReconnects(t *testing.T) {
	t.Parallel()
	generation := func(n int) http.Handler {
		server := sdk.NewServer(&sdk.Implementation{Name: "crm", Version: "1"}, &sdk.ServerOptions{Instructions: fmt.Sprintf("Version %d.", n)})
		sdk.AddTool(server, &sdk.Tool{Name: "echo", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdk.CallToolRequest, map[string]any) (*sdk.CallToolResult, any, error) {
			return textResult("ok"), nil, nil
		})
		return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	}
	var current atomic.Pointer[http.Handler]
	set1 := generation(1)
	current.Store(&set1)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { (*current.Load()).ServeHTTP(w, r) }))
	t.Cleanup(httpServer.Close)
	set := newSet(t, gmcp.StreamableHTTP(httpServer.URL))
	if _, err := set.Tools(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := set.Spec().Description
	if first != "Version 1." {
		t.Fatalf("description = %q", first)
	}
	// A restart: a new process that knows none of the old sessions.
	set2 := generation(2)
	current.Store(&set2)
	if _, err := set.Tools(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := set.Spec().Description; got != first {
		t.Fatalf("description changed from %q to %q after a reconnect", first, got)
	}
}
