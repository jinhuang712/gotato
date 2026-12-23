package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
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
		w.Header().Set("Content-Type", "text/event-stream")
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
	for _, args := range []string{
		"", "stop", "stop id extra", "pause", "pause id extra", "pause --json", "resume", "resume id prompt", "rename id", "fork id x", "fork id --at 0",
		"fork id --at 5 --before m1", "fork id --title \"   \"", "history id --limit -1",
		"message id --kind no", "list --limit -1", "events id --after -2", "events id --limit 0",
	} {
		if _, err := sessionCommand(t.Context(), nil, strings.Fields(args), nil); !errors.Is(err, ErrUsage) {
			t.Errorf("session %q: %v", args, err)
		}
	}
	if _, err := sessionCommand(t.Context(), nil, []string{"fork", "id", "--title", "   "}, nil); !errors.Is(err, ErrUsage) {
		t.Errorf("session fork blank title: %v", err)
	}
	for _, args := range [][]string{
		{"fork", "id", "--before", ""},
		{"fork", "id", "--cd", ""},
		{"fork", "id", "--title", ""},
		{"fork", "id", "--cd", filepath.Join(t.TempDir(), "missing")},
	} {
		if _, err := sessionCommand(t.Context(), nil, args, nil); !errors.Is(err, ErrUsage) {
			t.Errorf("session %v: %v", args, err)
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

func TestSessionPauseAndResumeSendOneBodilessRequest(t *testing.T) {
	for _, action := range []string{"pause", "resume"} {
		t.Run(action, func(t *testing.T) {
			var seen []string
			c := sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || len(body) > 0 {
					t.Errorf("body = %q, %v", body, err)
				}
				seen = append(seen, r.Method+" "+r.URL.Path)
				w.WriteHeader(http.StatusNoContent)
			})
			out, err := sessionCommand(t.Context(), c, []string{action, "a"}, strings.NewReader("not a prompt"))
			if err != nil || !reflect.DeepEqual(out, map[string]string{"id": "a"}) {
				t.Fatalf("%s = %+v, %v", action, out, err)
			}
			if want := []string{"POST /daemon/v1/sessions/a/" + action}; !slices.Equal(seen, want) {
				t.Fatalf("requests = %q, want %q", seen, want)
			}
		})
	}
}

func TestSessionPauseAndResumeReportARefusal(t *testing.T) {
	c := sessionServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		fmt.Fprint(w, `{"code":"invalid_state","message":"no Run is in flight","not_run":true}`)
	})
	for _, action := range []string{"pause", "resume"} {
		var out strings.Builder
		value, err := sessionCommand(t.Context(), c, []string{action, "a"}, nil)
		if err = writeResult(&out, value, err); !client.IsCode(err, "invalid_state") || exitCode(err) != 1 || out.Len() > 0 {
			t.Errorf("%s: stdout %q, error %v", action, out.String(), err)
		}
	}
}

// oneByOne serves each of sessions by its ID. The list answers with none of them,
// as the list of a Daemon leaves helpers out.
func oneByOne(t *testing.T, sessions map[string]string) *client.Client {
	t.Helper()
	return sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == contract.RouteSessions {
			fmt.Fprint(w, `{"sessions":[]}`)
			return
		}
		session, ok := sessions[strings.TrimPrefix(r.URL.Path, contract.RouteSessions+"/")]
		if r.Method != http.MethodGet || !ok {
			w.WriteHeader(http.StatusNotFound)
			session = `{"code":"not_found","message":"no such session"}`
		}
		fmt.Fprint(w, session)
	})
}

func TestSessionShowReportsPauseOfARunningSession(t *testing.T) {
	c := oneByOne(t, map[string]string{
		"going":   `{"id":"going","running":true}`,
		"pausing": `{"id":"pausing","running":true,"pause":"pausing"}`,
		"paused":  `{"id":"paused","running":true,"pause":"paused"}`,
		"helper":  `{"id":"helper","parent":"going","spawn_mode":"notify","running":true,"pause":"paused"}`,
	})
	for id, want := range map[string]any{"going": nil, "pausing": "pausing", "paused": "paused", "helper": "paused"} {
		var out strings.Builder
		value, err := sessionCommand(t.Context(), c, []string{"show", id}, nil)
		if err := writeResult(&out, value, err); err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
			t.Fatal(err)
		}
		pause, present := got["pause"]
		if got["id"] != id || got["running"] != true || pause != want || present != (want != nil) {
			t.Errorf("show %s = %s", id, out.String())
		}
	}
}

func TestSessionShow(t *testing.T) {
	c := oneByOne(t, map[string]string{"b": `{"id":"b","last":{"reply":"preview"}}`})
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

func TestSessionForkSendsAtWorkspaceAndTitle(t *testing.T) {
	dir := t.TempDir()
	wantDir, err := directory(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got contract.Fork
	c := sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/daemon/v1/sessions/s1/fork" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode fork: %v", err)
		}
		fmt.Fprintf(w, `{"id":"f1","workspace":%q,"title":"Baseline"}`, wantDir)
	})
	out, err := sessionCommand(t.Context(), c, []string{"fork", "s1", "--at", "14", "-C", dir, "--title", "Baseline"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	info, ok := out.(contract.SessionInfo)
	if !ok || info.ID != "f1" || got.At != 14 || got.Workspace != wantDir || got.Title != "Baseline" {
		t.Fatalf("fork out=%+v req=%+v", out, got)
	}
}

func TestSessionHistoryListsRunsStepsAndRewound(t *testing.T) {
	streamBody := strings.Join([]string{
		`event: stream`,
		`data: {"record_epoch":"ep1","head":14}`, ``,
		`event: run_started`,
		`data: {"kind":"run_started","number":3,"run_id":"r1"}`, ``,
		`event: message_committed`,
		`data: {"kind":"message_committed","number":4,"run_id":"r1","source":"prompt","message":{"id":"m1","role":"user","parts":[{"kind":"text","text":"inspect main"}]}}`, ``,
		`event: reply_ended`,
		`data: {"kind":"reply_ended","number":5,"run_id":"r1","message":{"id":"a1","role":"assistant","tool_calls":[{"id":"c1","tool_id":"read"}]}}`, ``,
		`event: tool_result_committed`,
		`data: {"kind":"tool_result_committed","number":6,"run_id":"r1","message":{"id":"tr1","role":"tool_result","tool_result":{"call_id":"c1","status":"ok","metadata":{"path":"/repo/main.go"}}}}`,
		``,
		`event: reply_ended`,
		`data: {"kind":"reply_ended","number":7,"run_id":"r1","message":{"id":"a2","role":"assistant","parts":[{"kind":"text","text":"looked good"}]}}`, ``,
		`event: run_ended`,
		`data: {"kind":"run_ended","number":8,"run_id":"r1","status":"completed"}`, ``,
		`event: run_started`,
		`data: {"kind":"run_started","number":9,"run_id":"r2"}`, ``,
		`event: message_committed`,
		`data: {"kind":"message_committed","number":10,"run_id":"r2","source":"prompt","message":{"id":"m2","role":"user","parts":[{"kind":"text","text":"wrong path"}]}}`, ``,
		`event: run_ended`,
		`data: {"kind":"run_ended","number":11,"run_id":"r2","status":"completed"}`, ``,
		`event: session_rewound`,
		`data: {"kind":"session_rewound","number":12,"kept":8}`, ``,
		`event: run_started`,
		`data: {"kind":"run_started","number":13,"run_id":"r3"}`, ``,
		`event: message_committed`,
		`data: {"kind":"message_committed","number":14,"run_id":"r3","source":"prompt","message":{"id":"m3","role":"user","parts":[{"kind":"text","text":"better path"}]}}`, ``,
	}, "\n") + "\n"
	c := sessionServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, streamBody)
	})
	out, err := sessionCommand(t.Context(), c, []string{"history", "s1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	hist, ok := out.(sessionHistory)
	if !ok || hist.Head != 14 || hist.Epoch != "ep1" || len(hist.Runs) != 3 {
		t.Fatalf("history = %+v", out)
	}
	r1, r2, r3 := hist.Runs[0], hist.Runs[1], hist.Runs[2]
	if r1.BeforeSeq != 2 || r1.EndSeq != 8 || r1.MessageID != "m1" || r1.Prompt != "inspect main" || r1.Reply != "looked good" || r1.Rewound {
		t.Fatalf("run 1 = %+v", r1)
	}
	if len(r1.Steps) != 4 || r1.Steps[2].Seq != 6 || r1.Steps[2].Tool != "read" || r1.Steps[2].Preview != "/repo/main.go" {
		t.Fatalf("run 1 steps = %+v", r1.Steps)
	}
	if !r2.Rewound || r3.Rewound || r3.Status != "running" {
		t.Fatalf("runs 2/3 = %+v / %+v", r2, r3)
	}
	limited, err := sessionCommand(t.Context(), c, []string{"history", "s1", "--limit", "1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h, ok := limited.(sessionHistory); !ok || len(h.Runs) != 1 || h.Runs[0].Run != 3 {
		t.Fatalf("limited history = %+v", limited)
	}
}

func TestNewestOfIncludesDetachAndSkipsHelpers(t *testing.T) {
	ws := t.TempDir()
	c := sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != contract.RouteSessions {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(contract.SessionList{
			Sessions: []contract.SessionInfo{
				{ID: "helper-wait", Workspace: ws, Parent: "root", SpawnMode: contract.SpawnModeWait},
				{ID: "helper-notify", Workspace: ws, Parent: "root", SpawnMode: contract.SpawnModeNotify},
				{ID: "detached-peer", Workspace: ws, Parent: "root", SpawnMode: contract.SpawnModeDetach},
				{ID: "root", Workspace: ws},
			},
		})
	})
	got, err := newestOf(t.Context(), c, ws)
	if err != nil {
		t.Fatalf("newestOf: %v", err)
	}
	if got != "detached-peer" {
		t.Fatalf("newestOf = %q, want %q", got, "detached-peer")
	}
}
