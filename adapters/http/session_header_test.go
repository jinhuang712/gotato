package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/runtime/host"
)

// The session-id header is how the load balancer finds a Session's writer, so
// the handler checks that it names the Session the request is about: a
// request that carries one ID in its header and another in its path would be
// routed to one instance and served for a Session that belongs to another.
func TestSessionIDHeaderMustAgreeWithThePath(t *testing.T) {
	server, runner := newServer(t)
	created, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/v1/sessions/" + created.ID},
		{http.MethodGet, "/v1/sessions/" + created.ID + "/events"},
		{http.MethodGet, "/v1/sessions/" + created.ID + "/context"},
		{http.MethodPost, "/v1/sessions/" + created.ID + "/runs"},
		{http.MethodPost, "/v1/sessions/" + created.ID + "/runs/stream"},
		{http.MethodPost, "/v1/sessions/" + created.ID + "/abort"},
		{http.MethodPost, "/v1/sessions/" + created.ID + "/fork"},
		{http.MethodPost, "/v1/sessions/" + created.ID + "/compact"},
		{http.MethodDelete, "/v1/sessions/" + created.ID},
	} {
		var body any
		if strings.HasSuffix(route.path, "/runs") || strings.HasSuffix(route.path, "/runs/stream") {
			body = map[string]any{"prompt": "hi"}
		}
		resp, data := via(server).send(t, route.method, route.path, body, map[string]string{"session-id": other.ID})
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(data), "session-id") {
			t.Fatalf("%s %s with a header for another Session = %d %s, want 400 naming session-id", route.method, route.path, resp.StatusCode, data)
		}
	}
	// The same ID, in any letter case of the header name, is accepted.
	resp, data := via(server).send(t, http.MethodGet, "/v1/sessions/"+created.ID, nil, map[string]string{"Session-Id": created.ID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("matching header = %d %s", resp.StatusCode, data)
	}
	// An empty header counts as none.
	resp, data = via(server).send(t, http.MethodGet, "/v1/sessions/"+created.ID, nil, map[string]string{"session-id": " "})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("blank header = %d %s", resp.StatusCode, data)
	}
	// The refused request did nothing: the Session still has no Run.
	if loaded, err := runner.Record(context.Background(), created.ID); err != nil || len(loaded.Runs) != 0 {
		t.Fatalf("a refused request changed the Session: %v", err)
	}
}

// A request that creates a Session answers with the new ID in the session-id
// header, so a client can send it on its next request and let the load balancer
// hash on it. A request that names an ID in its body must agree with its header.
func TestRequestsThatCreateASessionSetTheSessionIDHeader(t *testing.T) {
	server, _ := newServer(t)

	resp, data := via(server).send(t, http.MethodPost, "/v1/sessions", map[string]any{}, nil)
	var created record.Info
	_ = json.Unmarshal(data, &created)
	if resp.StatusCode != http.StatusCreated || created.ID == "" || resp.Header.Get("session-id") != created.ID {
		t.Fatalf("create: %d header %q body %s", resp.StatusCode, resp.Header.Get("session-id"), data)
	}

	resp, data = via(server).send(t, http.MethodPost, "/v1/sessions/"+created.ID+"/fork", nil, nil)
	var fork record.Info
	_ = json.Unmarshal(data, &fork)
	if resp.StatusCode != http.StatusCreated || fork.ID == "" || resp.Header.Get("session-id") != fork.ID {
		t.Fatalf("fork: %d header %q body %s", resp.StatusCode, resp.Header.Get("session-id"), data)
	}

	// An explicit ID in the body is the Session's ID, and the header must agree.
	resp, data = via(server).send(t, http.MethodPost, "/v1/sessions", map[string]any{"id": "mine"}, map[string]string{"session-id": "mine"})
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("session-id") != "mine" {
		t.Fatalf("create with a matching ID: %d header %q body %s", resp.StatusCode, resp.Header.Get("session-id"), data)
	}
	resp, data = via(server).send(t, http.MethodPost, "/v1/sessions", map[string]any{"id": "yours"}, map[string]string{"session-id": "mine"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("create with a header for another ID = %d %s, want 400", resp.StatusCode, data)
	}
	if status, _ := call(t, server, http.MethodGet, "/v1/sessions/yours", nil); status != http.StatusNotFound {
		t.Fatalf("the refused create made a Session: %d", status)
	}
}
