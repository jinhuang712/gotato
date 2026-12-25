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

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/folder"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

func sessionServer(t *testing.T, handler http.HandlerFunc) *client.Client {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	return client.New(client.Config{BaseURL: s.URL})
}

// workingDir is the real path of the directory the command runs in, by which the
// Daemon knows it.
func workingDir(t *testing.T) string {
	t.Helper()
	dir, err := folder.Resolve(".")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSessionSearchFiltersBeforeLimitAndOmitsReplies(t *testing.T) {
	workspace := workingDir(t)
	c := sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != contract.RouteSearch || r.URL.Query().Get("q") != "word" {
			t.Errorf("unexpected search %s", r.URL)
		}
		fmt.Fprintf(w, `{"sessions":[{"session":{"id":"wrong","workspace":"/else"}},
			{"session":{"id":"yes","workspace":%q,"last":{"status":"completed","reply":"secret"}}},
			{"session":{"id":"older","workspace":%q}}]}`, workspace, workspace)
	})
	args := strings.Fields("session list --search word --dir . --limit 1")
	list, err := answerOf[contract.SessionList](t, c, nil, args...)
	if err != nil {
		t.Fatal(err)
	}
	rows := list.Sessions
	if len(rows) != 1 || rows[0].ID != "yes" || rows[0].Last == nil || rows[0].Last.Reply != "" {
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
	args := strings.Fields("session message s --kind follow_up")
	sent, err := answerOf[contract.Sent](t, c, strings.NewReader("later\n"), args...)
	if err != nil || sent.MessageID != "m1" {
		t.Fatalf("message = %+v, %v", sent, err)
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
		page, err := answerOf[struct {
			Epoch  string            `json:"record_epoch"`
			Head   uint64            `json:"head"`
			Events []json.RawMessage `json:"events"`
		}](t, c, nil, append([]string{"session"}, strings.Fields(tc.args)...)...)
		if err != nil {
			t.Fatal(err)
		}
		if page.Head != 2 || page.Epoch != "e" || len(page.Events) != tc.want || page.Events == nil {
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
		if _, err := operate(t, nil, nil, append([]string{"session"}, strings.Fields(args)...)...); !errors.Is(err, ErrUsage) {
			t.Errorf("session %q: %v", args, err)
		}
	}
	if _, err := operate(t, nil, nil, "session", "fork", "id", "--title", "   "); !errors.Is(err, ErrUsage) {
		t.Errorf("session fork blank title: %v", err)
	}
	for _, args := range [][]string{
		{"fork", "id", "--before", ""},
		{"fork", "id", "--cd", ""},
		{"fork", "id", "--title", ""},
		{"fork", "id", "--cd", filepath.Join(t.TempDir(), "missing")},
	} {
		if _, err := operate(t, nil, nil, append([]string{"session"}, args...)...); !errors.Is(err, ErrUsage) {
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
	withdrawn, err := answerOf[contract.Withdrawn](t, c, nil, "session", "withdraw", "a", "b")
	if err != nil || withdrawn.Text != "withdrawn" {
		t.Fatalf("withdraw = %+v, %v", withdrawn, err)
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
			out, err := answerOf[map[string]string](t, c, strings.NewReader("not a prompt"), "session", action, "a")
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
		out, err := operate(t, c, nil, "session", action, "a")
		if !client.IsCode(err, "invalid_state") || exitCode(err) != 1 || out != "" {
			t.Errorf("%s: stdout %q, error %v", action, out, err)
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
		got, err := answerOf[map[string]any](t, c, nil, "session", "show", id)
		if err != nil {
			t.Fatal(err)
		}
		pause, present := got["pause"]
		if got["id"] != id || !says(got["running"], true) || pause != want || present != (want != nil) {
			t.Errorf("show %s = %v", id, got)
		}
	}
}

func TestSessionShow(t *testing.T) {
	c := oneByOne(t, map[string]string{"b": `{"id":"b","last":{"reply":"preview"}}`})
	session, err := answerOf[contract.SessionInfo](t, c, nil, "session", "show", "b")
	if err != nil || session.Last == nil || session.Last.Reply != "preview" {
		t.Fatalf("show = %+v, %v", session, err)
	}
	_, err = operate(t, c, nil, "session", "show", "c")
	if !client.IsCode(err, "not_found") {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestSessionForkSendsAtWorkspaceAndTitle(t *testing.T) {
	dir := t.TempDir()
	wantDir, err := folder.Resolve(dir)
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
	info, err := answerOf[contract.SessionInfo](t, c, nil, "session", "fork", "s1", "--at", "14", "-C", dir, "--title", "Baseline")
	if err != nil {
		t.Fatal(err)
	}
	if info.ID != "f1" || got.At != 14 || got.Workspace != wantDir || got.Title != "Baseline" {
		t.Fatalf("fork out=%+v req=%+v", info, got)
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
	hist, err := answerOf[sessionHistory](t, c, nil, "session", "history", "s1")
	if err != nil {
		t.Fatal(err)
	}
	if hist.Head != 14 || hist.Epoch != "ep1" || len(hist.Runs) != 3 {
		t.Fatalf("history = %+v", hist)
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
	limited, err := answerOf[sessionHistory](t, c, nil, "session", "history", "s1", "--limit", "1")
	if err != nil {
		t.Fatal(err)
	}
	if len(limited.Runs) != 1 || limited.Runs[0].Run != 3 {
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

// A folder is named by one rule in every operation: a name with nothing in it,
// or of no folder, is a wrong use, and nothing reaches the Daemon.
func TestANameOfNoFolderIsAWrongUse(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	for _, args := range [][]string{
		{"session", "list", "--dir", ""},
		{"session", "list", "--dir", gone},
		{"rules", "list", "--dir", ""},
		{"rules", "list", "--dir", gone},
		{"workspace", "create", "Docs", gone},
		{"session", "fork", "s1", "-C", gone},
	} {
		if out, err := operate(t, nil, nil, args...); exitCode(err) != exitUsage || out != "" {
			t.Errorf("%q = %v with exit code %d, want %d", args, err, exitCode(err), exitUsage)
		}
	}
	if _, err := parseOptions([]string{"-C", gone, "hello"}); exitCode(err) != exitUsage {
		t.Errorf("a prompt in no folder = %v, want a wrong use", err)
	}
}

// session history shows a prompt as its sender wrote it: without the lines and
// the frame that Gotato adds for the model.
func TestSessionHistoryShowsThePromptAsWritten(t *testing.T) {
	sent := []wording.Said{
		{Words: "look at [Image #1]", Files: []contract.Attachment{{Label: "Image #1", Path: "/tmp/a.png", Note: "PNG, 1 KB"}}},
		{Words: "check the tests", From: &contract.Sender{Kind: contract.SenderAgent, ID: "s-9", Expect: contract.SendExpectMustRespond}},
	}
	c := sessionServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: stream\ndata: {\"record_epoch\":\"e\",\"head\":4}\n\n")
		for i, said := range sent {
			text, metadata := said.Written("", "")
			message := models.UserMessage(text)
			message.Parts[0].Metadata = metadata
			run, at := models.RunID(fmt.Sprint("r", i)), uint64(2*i)
			for _, e := range []core.Event{
				core.RunStarted{RunID: run, Number: at + 1},
				core.MessageCommitted{RunID: run, Number: at + 2, Message: message},
			} {
				data, err := core.MarshalEvent(e)
				if err != nil {
					t.Error(err)
				}
				fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Kind(), data)
			}
		}
	})
	history, err := answerOf[sessionHistory](t, c, nil, "session", "history", "s")
	if err != nil {
		t.Fatal(err)
	}
	var prompts []string
	for _, run := range history.Runs {
		prompts = append(prompts, run.Prompt)
		if len(run.Steps) != 1 || run.Steps[0].Preview != run.Prompt {
			t.Errorf("the steps of %q = %+v", run.Prompt, run.Steps)
		}
	}
	if want := []string{"look at [Image #1]", "check the tests"}; !slices.Equal(prompts, want) {
		t.Errorf("prompts = %q, want %q", prompts, want)
	}
}
