package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// GET /v1/sessions answers a page, newest update first, with limit and cursor
// to walk through the rest.
func TestListSessionsPagesWithLimitAndCursor(t *testing.T) {
	server, _ := newServer(t)
	var created []string
	for range 3 {
		created = append(created, newSession(t, server, "echo"))
		time.Sleep(2 * time.Millisecond)
	}
	var seen []string
	path := "/v1/sessions?limit=2"
	pages := 0
	for {
		status, body := call(t, server, http.MethodGet, path, nil)
		var page store.ListPage
		if err := json.Unmarshal(body, &page); err != nil || status != http.StatusOK {
			t.Fatalf("list = %d %s (%v)", status, body, err)
		}
		pages++
		for _, info := range page.Infos {
			seen = append(seen, info.ID)
		}
		if page.Next == "" {
			if pages != 2 || len(page.Infos) != 1 {
				t.Fatalf("the last page holds %d Sessions after %d pages, want 1 after 2: %s", len(page.Infos), pages, body)
			}
			break
		}
		if len(page.Infos) != 2 || pages > 2 {
			t.Fatalf("page %d holds %d Sessions with next %q: %s", pages, len(page.Infos), page.Next, body)
		}
		path = "/v1/sessions?limit=2&cursor=" + url.QueryEscape(page.Next)
	}
	if want := []string{created[2], created[1], created[0]}; !slices.Equal(seen, want) {
		t.Fatalf("pages gave %v, want the newest first: %v", seen, want)
	}
}

func TestListSessionsRefusesABadLimitAndCursor(t *testing.T) {
	server, _ := newServer(t)
	for _, path := range []string{"/v1/sessions?limit=abc", "/v1/sessions?limit=-1", "/v1/sessions?cursor=not-a-cursor"} {
		status, body := call(t, server, http.MethodGet, path, nil)
		if status != http.StatusBadRequest || !strings.Contains(string(body), "invalid_argument") {
			t.Fatalf("GET %s = %d %s, want 400 invalid_argument", path, status, body)
		}
	}
}

// onlyRecords hides what a Records may also be, so that it is not a Lister.
type onlyRecords struct{ store.Records }

// A store that does not list leaves Sessions not_supported, which is a 400.
func TestListSessionsNeedsAStoreThatLists(t *testing.T) {
	m := store.NewMemoryStore()
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: store.Store{Records: onlyRecords{m}, Liveness: m},
	}, []profile.AgentProfile{{Name: "echo", Model: testkit.EchoModel{}}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)
	if _, err := runner.Sessions(context.Background(), store.ListQuery{}); !models.IsCode(err, models.CodeNotSupported) {
		t.Fatalf("Runner.Sessions = %v, want not_supported", err)
	}
	status, body := call(t, server, http.MethodGet, "/v1/sessions", nil)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "not_supported") {
		t.Fatalf("GET /v1/sessions = %d %s, want 400 not_supported", status, body)
	}
}
