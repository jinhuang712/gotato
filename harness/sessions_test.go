package harness

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// Without ResolveWorkspace, Harness accepts empty and logical workspaces
// without touching the local filesystem; with ResolveWorkspace, it delegates
// normalization and validation to the configured adapter.
func TestNewSessionWorkspace(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	if got := r.create("").Workspace; got != "" {
		t.Errorf("empty workspace = %q, want empty", got)
	}
	logical := r.create("lark:oc_chat_1")
	if logical.Workspace != "lark:oc_chat_1" {
		t.Errorf("logical workspace = %q, want lark:oc_chat_1", logical.Workspace)
	}
	var forked contract.SessionInfo
	elsewhere := contract.Fork{Workspace: "lark:oc_chat_2"}
	if status := r.do(http.MethodPost, path(contract.RouteFork, logical.ID), elsewhere, &forked); status != http.StatusCreated || forked.Workspace != "lark:oc_chat_2" {
		t.Fatalf("fork logical workspace = %d %+v, want 201 lark:oc_chat_2", status, forked)
	}
	var parent contract.SessionInfo
	r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Workspace: "lark:oc_chat_1", Parent: logical.ID}, &parent)
	if got := r.session(parent.ID); got.Parent != logical.ID || got.Workspace != "lark:oc_chat_1" {
		t.Errorf("child = %+v, want parent %s", got, logical.ID)
	}

	resolved := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *testConfig) {
		cfg.ResolveWorkspace = func(asked string) (string, error) {
			if asked == "bad" {
				return "", models.ErrorOf(models.CodeInvalidArgument, "bad workspace")
			}
			if asked == "" {
				return "default-ws", nil
			}
			return strings.TrimSuffix(asked, "/"), nil
		}
	})
	if got := resolved.create("").Workspace; got != "default-ws" {
		t.Errorf("resolved empty workspace = %q, want default-ws", got)
	}
	if got := resolved.create("proj/").Workspace; got != "proj" {
		t.Errorf("resolved workspace = %q, want proj", got)
	}
	if status := resolved.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Workspace: "bad"}, nil); status != http.StatusBadRequest {
		t.Errorf("rejected workspace = %d, want 400", status)
	}
}

// CreateSession accepts an explicit ID and caller metadata, rejects reserved
// keys and duplicate IDs, and preserves caller metadata across Fork.
func TestNewSessionIDAndMetadata(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	req := contract.NewSession{
		ID:        "lark-chat-42",
		Workspace: "tenant-a",
		Metadata:  map[string]string{"tenant_id": "t1", "chat_id": "oc_42"},
	}
	var created contract.SessionInfo
	if status := r.do(http.MethodPost, contract.RouteSessions, req, &created); status != http.StatusCreated {
		t.Fatalf("create = %d, want 201", status)
	}
	if created.ID != "lark-chat-42" || created.Metadata["tenant_id"] != "t1" || created.Metadata["chat_id"] != "oc_42" {
		t.Fatalf("created = %+v", created)
	}
	if status := r.do(http.MethodPost, contract.RouteSessions, req, nil); status != http.StatusConflict {
		t.Errorf("duplicate ID = %d, want 409", status)
	}
	if got := r.session(created.ID); got.Metadata["tenant_id"] != "t1" || got.Metadata["chat_id"] != "oc_42" {
		t.Errorf("listed metadata = %+v", got.Metadata)
	}
	var forked contract.SessionInfo
	if status := r.do(http.MethodPost, path(contract.RouteFork, created.ID), contract.Fork{}, &forked); status != http.StatusCreated {
		t.Fatalf("fork = %d, want 201", status)
	}
	if forked.Metadata["tenant_id"] != "t1" || forked.Metadata["chat_id"] != "oc_42" {
		t.Errorf("forked metadata = %+v, want caller metadata preserved", forked.Metadata)
	}
	for _, key := range []string{
		"gotato.agent",
		contract.SessionWorkspace,
		contract.SessionParent,
		contract.SessionTitle,
		contract.SessionTitleBy,
		contract.SessionVersions,
		contract.SessionForked,
	} {
		bad := contract.NewSession{Metadata: map[string]string{key: "x"}}
		if status := r.do(http.MethodPost, contract.RouteSessions, bad, nil); status != http.StatusBadRequest {
			t.Errorf("reserved metadata key %q = %d, want 400", key, status)
		}
	}
}

// Deleting a Session and recreating it under the same explicit ID must not
// resurrect cached byPerson, title, or ran facts from the previous Record.
func TestReusedSessionIDResetsCachedFacts(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	var first contract.SessionInfo
	if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{ID: "reuse-me", Workspace: "ws-1"}, &first); status != http.StatusCreated {
		t.Fatalf("first create = %d", status)
	}
	if status := r.rename(first.ID, "Old Person Title"); status != http.StatusNoContent {
		t.Fatalf("rename = %d", status)
	}
	r.completes(first.ID, contract.Prompt{Text: "hello"}, 1)
	if !r.h.TitleByPerson(models.SessionID(first.ID)) {
		t.Fatal("expected TitleByPerson true before delete")
	}
	if status := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, first.ID), nil, nil); status != http.StatusOK {
		t.Fatalf("delete = %d", status)
	}
	// Simulate another instance having cached stale facts before local recreation.
	r.h.sessions.reset(first.ID, facts{ran: true, runs: 1}.with(map[string]string{
		contract.SessionTitle: "Old Person Title", contract.SessionTitleBy: contract.TitleByPerson,
	}, nil))

	var second contract.SessionInfo
	if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{ID: "reuse-me", Workspace: "ws-2"}, &second); status != http.StatusCreated {
		t.Fatalf("second create = %d", status)
	}
	if second.Title != "" || r.h.TitleByPerson(models.SessionID(second.ID)) {
		t.Fatalf("recreated session resurrected old state: info=%+v byPerson=%t", second, r.h.TitleByPerson(models.SessionID(second.ID)))
	}
}

// GET RouteSession fetches one Session in O(1), returns 404 when missing, and
// list/search reads stay read-only without poisoning execution workspace state.
func TestGetSessionAndReadOnlyViewFacts(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	var created contract.SessionInfo
	req := contract.NewSession{ID: "direct-1", Workspace: "ws-new", Metadata: map[string]string{"chat": "oc_1"}}
	if status := r.do(http.MethodPost, contract.RouteSessions, req, &created); status != http.StatusCreated {
		t.Fatalf("create = %d", status)
	}
	var got contract.SessionInfo
	if status := r.do(http.MethodGet, path(contract.RouteSession, created.ID), nil, &got); status != http.StatusOK {
		t.Fatalf("GET RouteSession = %d, want 200", status)
	}
	if got.ID != "direct-1" || got.Workspace != "ws-new" || got.Metadata["chat"] != "oc_1" {
		t.Fatalf("GET RouteSession = %+v", got)
	}
	if status := r.do(http.MethodGet, path(contract.RouteSession, "missing"), nil, nil); status != http.StatusNotFound {
		t.Fatalf("GET missing session = %d, want 404", status)
	}

	// A stale read with an older createdAt must never overwrite the newer workspace.
	older := facts{workspace: "ws-old", createdAt: created.CreatedAt.Add(-time.Minute)}
	_ = r.h.sessions.remember(created.ID, older, r.h.sessions.changesSoFar())
	ws, err := r.h.Workspace(models.SessionID(created.ID))
	if err != nil || ws != "ws-new" {
		t.Fatalf("Workspace after stale remember = %q (%v), want ws-new", ws, err)
	}

	// Listing an uncached Session does not retain it in h.sessions.
	r.h.sessions.forget(created.ID)
	_ = r.list()
	if _, ok := r.h.sessions.factsOf(created.ID); ok {
		t.Fatal("listSessions populated execution cache h.sessions")
	}

	// Oversized limit is clamped to listLimit.
	q, err := parseListQuery(httptest.NewRequest(http.MethodGet, contract.RouteSessions+"?limit=999999", http.NoBody))
	if err != nil || q.Limit != listLimit {
		t.Fatalf("clamped limit = %d (%v), want %d", q.Limit, err, listLimit)
	}
}

// Deleting a Session and immediately recreating the same explicit ID serializes
// cleanup so delayed watcher SessionDeleted events cannot destroy the replacement.
func TestDeleteAndRecreateSameIDProtectsReplacement(t *testing.T) {
	t.Parallel()
	var forgets atomic.Int32
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(cfg *testConfig) {
		cfg.Forget = func(models.SessionID) { forgets.Add(1) }
	})
	var first contract.SessionInfo
	if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{ID: "rapid", Workspace: "ws-1"}, &first); status != http.StatusCreated {
		t.Fatalf("create 1 = %d", status)
	}
	if status := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, first.ID), nil, nil); status != http.StatusOK {
		t.Fatalf("delete = %d", status)
	}
	if got := forgets.Load(); got != 1 {
		t.Fatalf("forgets right after HTTP DELETE = %d, want 1", got)
	}
	var second contract.SessionInfo
	if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{ID: "rapid", Workspace: "ws-2"}, &second); status != http.StatusCreated {
		t.Fatalf("create 2 = %d", status)
	}
	// Simulate another delayed deletion event arriving after recreation.
	r.h.onSessionDeleted("rapid", first.CreatedAt)
	r.h.letters.Wait()
	ws, err := r.h.Workspace(models.SessionID("rapid"))
	if err != nil || ws != "ws-2" {
		t.Fatalf("replacement Workspace = %q (%v), want ws-2", ws, err)
	}
	if got := forgets.Load(); got != 1 {
		t.Fatalf("delayed delete invoked Forget again: %d, want 1", got)
	}
}

// GET RouteSessions paginates with limit and cursor and rejects invalid limits.
func TestListSessionsPagination(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	for range 5 {
		r.create("ws")
	}
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		route := contract.RouteSessions + "?limit=2"
		if cursor != "" {
			route += "&cursor=" + cursor
		}
		var page contract.SessionList
		if status := r.do(http.MethodGet, route, nil, &page); status != http.StatusOK {
			t.Fatalf("page %d = %d, want 200", pages, status)
		}
		pages++
		for _, s := range page.Sessions {
			seen[s.ID] = true
		}
		if page.Next == "" {
			break
		}
		cursor = page.Next
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}
	if len(seen) != 5 || pages < 3 {
		t.Errorf("seen = %d sessions across %d pages, want 5 sessions across >=3 pages", len(seen), pages)
	}
	for _, bad := range []string{"0", "-1", "abc"} {
		if status := r.do(http.MethodGet, contract.RouteSessions+"?limit="+bad, nil, nil); status != http.StatusBadRequest {
			t.Errorf("limit=%s = %d, want 400", bad, status)
		}
	}
}

func TestNewSessionInitialModelAndEffort(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	const model = "anthropic/claude-opus-5-5"
	const effort = "low"
	var s contract.SessionInfo
	request := contract.NewSession{Workspace: t.TempDir(), Model: "claude-opus-5-5", Effort: effort}
	if status := r.do(http.MethodPost, contract.RouteSessions, request, &s); status != http.StatusCreated {
		t.Fatalf("create = %d, want 201", status)
	}
	if s.Model != model || s.Effort != effort {
		t.Errorf("new session = %s@%s, want %s@%s", s.Model, s.Effort, model, effort)
	}
	events := r.storedOf(s.ID)
	if len(events) == 0 {
		t.Fatal("new session has no events")
	}
	created, ok := events[0].(core.SessionCreated)
	if !ok || created.Metadata[contract.SessionAgent] != model+"@"+effort {
		t.Errorf("first event = %+v, want SessionCreated with agent %s@%s", events[0], model, effort)
	}
}

func TestNewSessionRejectsInvalidModelOrEffort(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	dir := t.TempDir()
	for _, tc := range []struct {
		name    string
		request contract.NewSession
		message string
	}{
		{"unknown model", contract.NewSession{Workspace: dir, Model: "missing"}, "model missing is not offered"},
		{"unsupported effort", contract.NewSession{Workspace: dir, Effort: "missing"}, "does not take the effort missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var answer errorBody
			status := r.do(http.MethodPost, contract.RouteSessions, tc.request, &answer)
			if status != http.StatusBadRequest || answer.Code != string(models.CodeInvalidArgument) || !strings.Contains(answer.Message, tc.message) {
				t.Errorf("create = %d %+v, want 400 invalid_argument with %q", status, answer, tc.message)
			}
		})
	}
	if got := len(r.list().Sessions); got != 0 {
		t.Errorf("list returned %d Sessions after rejected requests, want none", got)
	}
}

// A Prompt's Model and Effort choose the profile, and stay for the next
// Prompt that names none.
func TestModelAndEffortAreRemembered(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	s := r.create(t.TempDir())
	if d := r.h.setup(); s.Model != d.DefaultModel || s.Effort != d.DefaultEffort || d.DefaultModel == "" {
		t.Errorf("new session %s@%s, want the defaults", s.Model, s.Effort)
	}
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi", Model: "anthropic/claude-opus-5-5", Effort: "low"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "the first run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "again"}); status != http.StatusAccepted {
		t.Fatalf("second prompt = %d", status)
	}
	testkit.Eventually(t, "the second run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 2 })
	got := r.session(s.ID)
	if got.Model != "anthropic/claude-opus-5-5" || got.Effort != "low" {
		t.Errorf("session %s@%s, want anthropic/claude-opus-5-5@low", got.Model, got.Effort)
	}
	if agent := r.metadata(s.ID)["gotato.agent"]; agent != "anthropic/claude-opus-5-5@low" {
		t.Errorf("gotato.agent = %q", agent)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if strings.Count(strings.Join(r.chosen, " "), "anthropic/claude-opus-5-5@low") != 1 {
		t.Errorf("models built = %q, want anthropic/claude-opus-5-5@low once", r.chosen)
	}
}

// Sessions stay across two Harnesses on one DataDir.
func TestSessionsAreKeptAcrossRestarts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	model := testkit.NewFakeModel(testkit.Text("done"))
	first := newRig(t, model, func(cfg *testConfig) { cfg.DataDir = dir })
	s := first.create(t.TempDir())
	if err := first.h.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	second := newRig(t, model, func(cfg *testConfig) { cfg.DataDir = dir })
	got := second.session(s.ID)
	if got.Workspace != s.Workspace {
		t.Errorf("workspace after restart = %q, want %q", got.Workspace, s.Workspace)
	}
	if status, _ := second.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt after restart = %d", status)
	}
	testkit.Eventually(t, "the run", func() bool { return second.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
}

// RouteEvents sends sessions on create, Run start and Run end, and counts
// its Client.
func TestEventsNoticeSessions(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("done"))
	r := newRig(t, model, nil)
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.server.URL+contract.RouteEvents, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := r.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if got := r.h.Leases().Clients; got != 1 {
		t.Errorf("clients = %d, want 1", got)
	}
	kinds := make(chan string, 64)
	go readNotices(response, kinds)
	s := r.create(t.TempDir())
	expect(t, kinds, contract.NoticeSessions, "on create")
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	expect(t, kinds, contract.NoticeSessions, "on run start")
	drain(kinds)
	release()
	expect(t, kinds, contract.NoticeSessions, "on run end")
	cancel()
	testkit.Eventually(t, "the client to leave", func() bool { return r.h.Leases().Clients == 0 })
}

// readNotices sends the kind of every frame of an events stream.
func readNotices(response *http.Response, kinds chan<- string) {
	defer close(kinds)
	scanner := bufio.NewScanner(response.Body)
	for scanner.Scan() {
		if kind, ok := strings.CutPrefix(scanner.Text(), "event: "); ok {
			kinds <- kind
		}
	}
}

// expect waits for a notice of kind.
func expect(t *testing.T, kinds <-chan string, kind, when string) {
	t.Helper()
	timeout := time.After(testkit.HangLimit)
	for {
		select {
		case got, ok := <-kinds:
			if !ok {
				t.Fatalf("the stream ended with no %s notice %s", kind, when)
			}
			if got == kind {
				return
			}
		case <-timeout:
			t.Fatalf("no %s notice %s", kind, when)
		}
	}
}

// drain drops the notices already sent.
func drain(kinds <-chan string) {
	for {
		select {
		case <-kinds:
		default:
			return
		}
	}
}
