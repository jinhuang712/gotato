package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func sessionServer(t *testing.T, handler http.HandlerFunc) *client.Client {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	return client.New(client.Config{BaseURL: s.URL})
}

func TestSessionSearchFiltersBeforeLimitAndOmitsReplies(t *testing.T) {
	c := sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != contract.RouteSearch || r.URL.Query().Get("q") != "word" {
			t.Errorf("unexpected search %s", r.URL)
		}
		workspace, err := filepath.Abs(".")
		if err != nil {
			t.Error(err)
		}
		fmt.Fprintf(w, `{"sessions":[{"session":{"id":"wrong","workspace":"/else"}},
			{"session":{"id":"yes","workspace":%q,"last":{"status":"completed","reply":"secret"}}},
			{"session":{"id":"older","workspace":%q}}]}`, workspace, workspace)
	})
	args := strings.Fields("list --search word --dir . --limit 1")
	out, err := sessionCommand(t.Context(), c, args, nil)
	if err != nil {
		t.Fatal(err)
	}
	list, ok := out.(contract.SessionList)
	rows := list.Sessions
	if !ok || len(rows) != 1 || rows[0].ID != "yes" || rows[0].Last == nil || rows[0].Last.Reply != "" {
		t.Fatalf("sessions = %+v", rows)
	}
}

func TestSessionMessageFromStdin(t *testing.T) {
	c := sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
		var m contract.Message
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil || m.Kind != contract.MessageFollowUp || m.Text != "later" {
			t.Errorf("message = %+v, %v", m, err)
		}
		fmt.Fprint(w, `{"queued":true,"message_id":"m1"}`)
	})
	args := strings.Fields("message s --kind follow_up")
	out, err := sessionCommand(t.Context(), c, args, strings.NewReader("later\n"))
	sent, ok := out.(contract.Sent)
	if err != nil || !ok || sent.MessageID != "m1" {
		t.Fatalf("message = %+v, %v", out, err)
	}
}

func TestSessionEventsStopAtHeadOrLimit(t *testing.T) {
	c := sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "event: stream\ndata: {\"record_epoch\":\"e\",\"head\":2}\n\n")
		if r.URL.Query().Get("after") == "" {
			fmt.Fprint(w, "event: run_started\ndata: {\"kind\":\"run_started\",\"number\":1}\n\n")
		}
		// EOF before another Event makes an extra read fail.
	})
	for _, tc := range []struct {
		args string
		want int
	}{{"events s --after 2", 0}, {"events s --limit 1", 1}} {
		out, err := sessionCommand(t.Context(), c, strings.Fields(tc.args), nil)
		if err != nil {
			t.Fatal(err)
		}
		page, ok := out.(eventPage)
		if !ok || page.Head != 2 || page.Epoch != "e" || len(page.Events) != tc.want || page.Events == nil {
			t.Fatalf("%s = %+v", tc.args, page)
		}
	}
}

func TestInvalidSessionCommand(t *testing.T) {
	for _, args := range []string{"", "stop", "stop id extra", "rename id", "fork id x", "message id --kind no", "list --limit -1", "events id --after -2", "events id --limit 0"} {
		if _, err := sessionCommand(t.Context(), nil, strings.Fields(args), nil); !errors.Is(err, ErrUsage) {
			t.Errorf("session %q: %v", args, err)
		}
	}
}

func TestSessionWithdraw(t *testing.T) {
	c := sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/daemon/v1/sessions/a/messages/b" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		fmt.Fprint(w, `{"text":"withdrawn"}`)
	})
	out, err := sessionCommand(t.Context(), c, []string{"withdraw", "a", "b"}, nil)
	withdrawn, ok := out.(contract.Withdrawn)
	if err != nil || !ok || withdrawn.Text != "withdrawn" {
		t.Fatalf("withdraw = %+v, %v", out, err)
	}
}

func TestSessionShow(t *testing.T) {
	c := sessionServer(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"sessions":[{"id":"a"},{"id":"b","last":{"reply":"preview"}}]}`)
	})
	out, err := sessionCommand(t.Context(), c, []string{"show", "b"}, nil)
	session, ok := out.(contract.SessionInfo)
	if err != nil || !ok || session.Last == nil || session.Last.Reply != "preview" {
		t.Fatalf("show = %+v, %v", out, err)
	}
	_, err = sessionCommand(t.Context(), c, []string{"show", "c"}, nil)
	if !client.IsCode(err, "not_found") {
		t.Fatalf("unexpected error %v", err)
	}
}
