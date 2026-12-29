package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

func TestSessionsFollowsPaginationCursorsAndDeduplicates(t *testing.T) {
	var cursors []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != contract.RouteSessions {
			http.NotFound(w, r)
			return
		}
		cursor := r.URL.Query().Get("cursor")
		cursors = append(cursors, cursor)
		w.Header().Set("Content-Type", "application/json")
		switch cursor {
		case "":
			_ = json.NewEncoder(w).Encode(contract.SessionList{
				Sessions: []contract.SessionInfo{{ID: "s1"}, {ID: "s2"}},
				Next:     "p2",
			})
		case "p2":
			// s2 overlaps across page boundary; s3 is new.
			_ = json.NewEncoder(w).Encode(contract.SessionList{
				Sessions: []contract.SessionInfo{{ID: "s2"}, {ID: "s3"}},
				Next:     "",
			})
		default:
			t.Errorf("unexpected cursor %q", cursor)
		}
	}))
	t.Cleanup(srv.Close)

	c := New(Config{BaseURL: srv.URL})
	got, err := c.Sessions(context.Background())
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	if len(got) != 3 || got[0].ID != "s1" || got[1].ID != "s2" || got[2].ID != "s3" {
		t.Fatalf("sessions = %+v, want [s1 s2 s3]", got)
	}
	if len(cursors) != 2 || cursors[0] != "" || cursors[1] != "p2" {
		t.Fatalf("cursors = %v, want [\"\" \"p2\"]", cursors)
	}
}
