package mcp_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	gmcp "github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestListChangedIsSeenWhenTheCacheIsKept(t *testing.T) {
	t.Parallel()
	for _, tc := range []transportCase{{"in-memory", inMemory}, {"streamable-http", overHTTP}} {
		t.Run(tc.name, func(t *testing.T) {
			server := newServer()
			// The cache is long, so only the server's notification can refresh it.
			set := newSet(t, tc.make(t, server), gmcp.WithListCache(time.Hour))
			before := toolIDs(t, set)
			addTool(server, "late")
			deadline := time.Now().Add(10 * time.Second)
			for {
				after := toolIDs(t, set)
				if slices.Contains(after, "late") {
					if len(after) != len(before)+1 {
						t.Fatalf("tools = %v, was %v", after, before)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("list_changed never reached the ToolSet")
				}
				time.Sleep(20 * time.Millisecond)
			}
			server.RemoveTools("late")
			deadline = time.Now().Add(10 * time.Second)
			for slices.Contains(toolIDs(t, set), "late") {
				if time.Now().After(deadline) {
					t.Fatal("removal never reached the ToolSet")
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
}

// addTool adds a Tool that answers its own name.
func addTool(server *sdk.Server, name string) {
	server.AddTool(&sdk.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return textResult(name), nil
		})
}

// addNotified adds a Tool to server and waits until the ToolSet has counted the
// server's list_changed.
func addNotified(t *testing.T, server *sdk.Server, set *gmcp.ToolSet, name string) {
	t.Helper()
	before := set.ListGen()
	addTool(server, name)
	deadline := time.Now().Add(10 * time.Second)
	for set.ListGen() == before {
		if time.Now().After(deadline) {
			t.Fatal("list_changed never reached the ToolSet")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAFailedListingKeepsListChanged(t *testing.T) {
	t.Parallel()
	t.Run("canceled", func(t *testing.T) {
		server := newServer()
		set := newSet(t, inMemory(t, server), gmcp.WithListCache(time.Hour))
		toolIDs(t, set)
		addNotified(t, server, set, "late")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := set.Tools(ctx); err == nil {
			t.Fatal("a listing on a canceled context did not fail")
		}
		if !slices.Contains(toolIDs(t, set), "late") {
			t.Fatal("after a failed listing the kept list was served, not the changed one")
		}
	})
	t.Run("server error", func(t *testing.T) {
		server := newServer()
		var failNext atomic.Bool
		handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
		httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				body, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(body))
				if bytes.Contains(body, []byte(`"tools/list"`)) && failNext.CompareAndSwap(true, false) {
					http.Error(w, "upstream blip", http.StatusBadGateway)
					return
				}
			}
			handler.ServeHTTP(w, r)
		}))
		t.Cleanup(httpServer.Close)
		set := newSet(t, gmcp.StreamableHTTP(httpServer.URL), gmcp.WithListCache(time.Hour))
		toolIDs(t, set)
		addNotified(t, server, set, "late")
		failNext.Store(true)
		if _, err := set.Tools(context.Background()); err == nil {
			t.Fatal("a listing the server answered 502 did not fail")
		}
		if !slices.Contains(toolIDs(t, set), "late") {
			t.Fatal("after a failed listing the kept list was served, not the changed one")
		}
	})
}

func TestASlowOlderListingDoesNotReplaceANewerList(t *testing.T) {
	t.Parallel()
	server := newServer()
	var hold atomic.Bool
	var lists atomic.Int32
	held, release := make(chan struct{}), make(chan struct{})
	// The held listing reads the server's tools first and answers later, so
	// what it answers is older than a listing that starts after it.
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if method != "tools/list" {
				return next(ctx, method, req)
			}
			lists.Add(1)
			result, err := next(ctx, method, req)
			if hold.CompareAndSwap(true, false) {
				close(held)
				<-release
			}
			return result, err
		}
	})
	set := newSet(t, inMemory(t, server), gmcp.WithListCache(time.Hour))
	toolIDs(t, set)
	hold.Store(true)
	addNotified(t, server, set, "early")
	slow := make(chan error, 1)
	go func() {
		_, err := set.Tools(context.Background())
		slow <- err
	}()
	<-held
	addNotified(t, server, set, "late")
	if !slices.Contains(toolIDs(t, set), "late") {
		t.Fatal("the listing after the change did not see it")
	}
	close(release)
	if err := <-slow; err != nil {
		t.Fatal(err)
	}
	want := lists.Load()
	if !slices.Contains(toolIDs(t, set), "late") {
		t.Fatal("the slow, older listing replaced the newer list")
	}
	if got := lists.Load(); got != want {
		t.Fatalf("the newer list was not kept: %d listings, want %d", got, want)
	}
}

func TestANewConnectionRefreshesAKeptList(t *testing.T) {
	t.Parallel()
	server := newServer()
	set := newSet(t, inMemory(t, server), gmcp.WithListCache(time.Hour))
	tools, err := set.Tools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The server ends the connection, and changes its tools while none is
	// open, so no list_changed reaches the ToolSet.
	for session := range server.Sessions() {
		_ = session.Close()
	}
	addTool(server, "late")
	echo := toolNamed(t, tools, "echo")
	// A call fails until the ToolSet sees the connection closed and drops
	// it; the next connects again.
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, err := echo.Execute(context.Background(), models.ToolUse{Arguments: []byte(`{}`)}, nil)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !slices.Contains(toolIDs(t, set), "late") {
		t.Fatal("after a new connection the list kept from the old one was served")
	}
}

func TestWithoutACacheEveryResolutionAsksTheServer(t *testing.T) {
	server := newServer()
	set := newSet(t, inMemory(t, server))
	if slices.Contains(toolIDs(t, set), "late") {
		t.Fatal("unexpected tool")
	}
	addTool(server, "late")
	if !slices.Contains(toolIDs(t, set), "late") {
		t.Fatal("a new tool is not seen at the next resolution")
	}
}
