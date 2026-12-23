package harness

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/store"
)

// streamModel is a model whose one stream says what a test sends it, and ends
// when says is closed.
type streamModel struct {
	says chan models.ModelEvent
}

func (m streamModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	return m, nil
}
func (m streamModel) Config() models.ModelConfig { return models.ModelConfig{} }
func (m streamModel) Close() error               { return nil }
func (m streamModel) Recv(ctx context.Context) (models.ModelEvent, error) {
	select {
	case ev, open := <-m.says:
		if !open {
			return models.ModelEvent{}, io.EOF
		}
		return ev, nil
	case <-ctx.Done():
		return models.ModelEvent{}, ctx.Err()
	}
}

func (m streamModel) say(text string) {
	m.says <- models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: text}
}

// clusterNode is one Instance of a shared Store, served over HTTP, which notes
// the Authorization headers that reach it.
type clusterNode struct {
	h      *Harness
	server *httptest.Server
	client *client.Client
	mu     sync.Mutex
	auths  []string
}

func newClusterNode(t *testing.T, shared store.Store, model models.Model, allow func(string) bool) *clusterNode {
	t.Helper()
	node := &clusterNode{}
	var handler http.Handler
	node.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "" {
			node.mu.Lock()
			node.auths = append(node.auths, auth)
			node.mu.Unlock()
		}
		handler.ServeHTTP(w, r)
	}))
	var fwd *ForwardConfig
	if allow != nil {
		fwd = &ForwardConfig{Allow: allow}
	}
	h, err := New(Config{
		Store:      shared,
		Address:    node.server.URL,
		Forward:    fwd,
		StreamPoll: 25 * time.Millisecond,
		Models:     &memoryModels{key: "k", defaultModel: "db/model-1", model: model},
	})
	if err != nil {
		node.server.Close()
		t.Fatalf("New: %v", err)
	}
	handler = h.Handler()
	node.h = h
	node.client = client.New(client.Config{BaseURL: node.server.URL})
	t.Cleanup(func() {
		node.server.CloseClientConnections()
		node.server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
		defer cancel()
		if err := h.Close(ctx); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return node
}

// closedLoopbackURL is the URL of a port that refuses connections.
func closedLoopbackURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return "http://" + addr
}

// heldByPeer has the Instance instance, live at address, write the Session.
func heldByPeer(t *testing.T, shared store.Store, session, instance, address string) {
	t.Helper()
	if err := shared.Liveness.Beat(t.Context(), store.InstanceRow{ID: instance, Address: address}, time.Minute); err != nil {
		t.Fatal(err)
	}
	w, err := store.OpenWriter(t.Context(), shared.Records, session, instance)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Release(context.Background()) })
}
