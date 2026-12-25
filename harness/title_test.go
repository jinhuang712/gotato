package harness

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/protocol"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// rename posts a title and returns the status.
func (r *rig) rename(id, title string) int {
	r.t.Helper()
	return r.do(http.MethodPost, path(contract.RouteTitle, id), contract.Rename{Title: title}, nil)
}

// reportsTitle is a model whose first reply reports the title "Fix login".
func reportsTitle() *testkit.FakeModel {
	call := models.ToolCall{ID: "c1", ToolID: contract.ToolUpdateSession, Arguments: []byte(`{"title":"Fix login"}`)}
	return testkit.NewFakeModel(testkit.ToolCalls(call), testkit.Text("done"))
}

// withUpdateSession gives the Agent the tool it reports its title with.
func withUpdateSession(cfg *testConfig) {
	cfg.Tools = []models.Tool{testkit.NewFakeTool(contract.ToolUpdateSession, "ok")}
}

// A title the person gives is stored at once, with who gave it, and the
// title the Agent reports later replaces it neither in the list nor in the
// store.
func TestATitleThePersonGaveIsKept(t *testing.T) {
	t.Parallel()
	r := newRig(t, reportsTitle(), withUpdateSession)
	s := r.create(t.TempDir())
	if status := r.rename(s.ID, "  Login bug  "); status != http.StatusNoContent {
		t.Fatalf("rename = %d, want 204", status)
	}
	meta := r.metadata(s.ID)
	if meta[contract.SessionTitle] != "Login bug" || meta[contract.SessionTitleBy] != contract.TitleByPerson {
		t.Errorf("stored metadata = %v", meta)
	}
	if got := r.session(s.ID).Title; got != "Login bug" {
		t.Errorf("listed title = %q", got)
	}
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "fix it"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "the run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	testkit.Eventually(t, "not running", func() bool { return !r.session(s.ID).Running })
	if got := r.session(s.ID).Title; got != "Login bug" {
		t.Errorf("listed title after the Agent reported one = %q", got)
	}
	if got := r.metadata(s.ID)[contract.SessionTitle]; got != "Login bug" {
		t.Errorf("stored title after the Agent reported one = %q", got)
	}
}

// A title given while a Run goes reaches the list and the store before it ends,
// also from a Daemon that ends once the Run has, as one that was upgraded does.
func TestATitleGivenDuringARunIsStoredImmediately(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("done"))
	r := newRig(t, model, nil)
	defer release()
	s := r.create(t.TempDir())
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "first words"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "the blocked model call", func() bool { return model.Calls() == 1 })
	named := func(title string) {
		t.Helper()
		if status := r.rename(s.ID, title); status != http.StatusNoContent {
			t.Fatalf("rename to %q = %d, want 204", title, status)
		}
		if got := r.session(s.ID).Title; got != title {
			t.Errorf("the title listed during the Run is %q, want %q", got, title)
		}
		if meta := r.metadata(s.ID); meta[contract.SessionTitle] != title || meta[contract.SessionTitleBy] != contract.TitleByPerson {
			t.Errorf("the metadata stored during the Run is %v, want the title %q of the person", meta, title)
		}
	}
	named("Named while running")

	drained := make(chan error, 1)
	go func() { drained <- r.h.Drain(context.Background()) }()
	testkit.Eventually(t, "the drain to begin", r.h.runner.Draining)
	named("Named while the Daemon ends")
	release()
	if err := testkit.Receive(t, "the end of the drain", drained); err != nil {
		t.Error(err)
	}
}

func TestATitleReportedDuringARunIsStoredImmediately(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	waiting := make(chan struct{})
	model := testkit.NewFuncModel(func(ctx context.Context, request models.ModelRequest) (testkit.Script, error) {
		if len(testkit.ToolResults(request)) == 0 {
			call := models.ToolCall{ID: "c1", ToolID: contract.ToolUpdateSession, Arguments: []byte(`{"title":"Fix login"}`)}
			return testkit.ToolCalls(call), nil
		}
		close(waiting)
		select {
		case <-release:
			return testkit.Text("done"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	r := newRig(t, nil, func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return model, nil }
		cfg.Tools = []models.Tool{protocol.UpdateSession(func(models.SessionID) bool { return false })}
	})
	defer close(release)
	s := r.create(t.TempDir())
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "first words"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Receive(t, "the Run to reach the second model call", waiting)
	testkit.Eventually(t, "the reported title in the stored Record", func() bool {
		return r.metadata(s.ID)[contract.SessionTitle] == "Fix login"
	})
	if status := r.rename(s.ID, "Fix login"); status != http.StatusNoContent {
		t.Fatalf("rename = %d, want 204", status)
	}
	if got := r.metadata(s.ID)[contract.SessionTitleBy]; got != contract.TitleByPerson {
		t.Fatalf("same-title rename: stored title source = %q, want %q", got, contract.TitleByPerson)
	}
}

// Once the person gave a title none of the Agent's waits any more, and a write of
// an older title of the Agent leaves a newer one to store.
func TestWhichTitleWaitsToBeStored(t *testing.T) {
	t.Parallel()
	h := &Harness{sessions: newSessionBook()}
	h.sessions.reset("s", titled("First"))
	for _, title := range []string{"Second", "Third"} {
		h.sessions.note("s", map[string]string{contract.SessionTitle: title})
	}
	h.sessions.store("s", map[string]string{contract.SessionTitle: "Second"})
	if f, _ := h.sessions.factsOf("s"); f.title != "Third" || f.unstored[contract.SessionTitle] != "Third" {
		t.Errorf("after the write of the second title the facts are %+v, want the third to wait", f)
	}
	h.sessions.store("s", map[string]string{contract.SessionTitle: "Third", contract.SessionTitleBy: contract.TitleByPerson})
	h.sessions.note("s", map[string]string{contract.SessionTitle: "Fourth"})
	if f, _ := h.sessions.factsOf("s"); f.title != "Third" || !f.byPerson || len(f.unstored) != 0 {
		t.Errorf("after the person's title the facts are %+v, want it alone", f)
	}
}

// A title the Agent reported in a Run that the Daemon's stop ends is stored,
// so the Daemon started next on the same files lists the Session under it.
func TestATitleReportedInARunTheStopEndsIsKept(t *testing.T) {
	t.Parallel()
	title := models.ToolCall{ID: "c1", ToolID: contract.ToolUpdateSession, Arguments: []byte(`{"title":"Fix login"}`)}
	wait := models.ToolCall{ID: "c2", ToolID: "wait", Arguments: []byte(`{}`)}
	model := testkit.NewFakeModel(testkit.ToolCalls(title), testkit.ToolCalls(wait), testkit.Text("done"))
	waiting := testkit.NewFakeTool("wait", "ok")
	waiting.Handler = func(ctx context.Context, _ models.ToolUse) (models.ToolResult, error) {
		<-ctx.Done()
		return models.ToolResult{}, ctx.Err()
	}
	dir := t.TempDir()
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.DataDir = dir
		cfg.Tools = []models.Tool{testkit.NewFakeTool(contract.ToolUpdateSession, "ok"), waiting}
	})
	s := r.create(t.TempDir())
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "first words"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "the reported title in the list", func() bool { return r.session(s.ID).Title == "Fix login" })
	// The Daemon stops as daemon.stop does: it drains, and then it closes.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_ = r.h.Drain(ctx)
	closeCtx, cancelClose := context.WithTimeout(context.Background(), testkit.HangLimit)
	defer cancelClose()
	_ = r.h.Close(closeCtx)

	next := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *testConfig) { cfg.DataDir = dir })
	if got := next.session(s.ID).Title; got != "Fix login" {
		t.Errorf("the next Daemon lists the Session as %q, want the title the Agent reported", got)
	}
}

// A blank title is refused, and so is a Session that does not exist.
func TestARenameIsChecked(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	s := r.create(t.TempDir())
	if status := r.rename(s.ID, " \n "); status != http.StatusBadRequest {
		t.Errorf("blank title = %d, want 400", status)
	}
	if status := r.rename("missing", "A title"); status != http.StatusNotFound {
		t.Errorf("missing session = %d, want 404", status)
	}
}

// A first title is the prompt's first line, cut between words to fit
// titleRunes, with "…" when something was left out.
func TestTheFirstTitleIsCutBetweenWords(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", titleRunes+5)
	cases := []struct{ text, want string }{
		{"  Fix the login page \nand more", "Fix the login page"},
		{"In work/demo, read list.txt, then write sorted.md with the ten lines sorted",
			"In work/demo, read list.txt, then write sorted.md with the…"},
		{long, long[:titleRunes] + "…"},
		{strings.Repeat("y", titleRunes-1) + " z", strings.Repeat("y", titleRunes-1) + "…"},
		{strings.Repeat("w", titleRunes), strings.Repeat("w", titleRunes)},
		{strings.Repeat("é", titleRunes+1), strings.Repeat("é", titleRunes) + "…"},
	}
	for _, c := range cases {
		if got := titleOf(wording.Said{Words: c.text}); got != c.want {
			t.Errorf("titleOf(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}

// A title update_session refused shows neither in the list nor in the store:
// the title stays the first line of the prompt.
func TestARefusedTitleIsNotTaken(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 100)
	call := models.ToolCall{ID: "c1", ToolID: contract.ToolUpdateSession, Arguments: []byte(`{"title":"` + long + `"}`)}
	model := testkit.NewFakeModel(testkit.ToolCalls(call), testkit.Text("done"))
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.Tools = []models.Tool{protocol.UpdateSession(func(models.SessionID) bool { return false })}
	})
	s := r.create(t.TempDir())
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "first words"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "the run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	testkit.Eventually(t, "not running", func() bool { return !r.session(s.ID).Running })
	var refused bool
	for _, event := range r.storedOf(s.ID) {
		if e, ok := event.(core.ToolResultCommitted); ok && e.CallID == "c1" {
			refused = e.Status == models.ToolResultStatusFailed
		}
	}
	if !refused {
		t.Fatal("update_session did not refuse the long title")
	}
	if got := r.session(s.ID).Title; got != "first words" {
		t.Errorf("listed title = %q, want the prompt's first words", got)
	}
	if got := r.metadata(s.ID)[contract.SessionTitle]; got != "first words" {
		t.Errorf("stored title = %q, want the prompt's first words", got)
	}
}

// When the person gave the title, update_session tells the Agent that its
// title is not shown, and the person's title stays.
func TestTheAgentIsToldATitleThePersonGaveStays(t *testing.T) {
	t.Parallel()
	var r *rig
	r = newRig(t, reportsTitle(), func(cfg *testConfig) {
		cfg.Tools = []models.Tool{protocol.UpdateSession(func(id models.SessionID) bool { return r.h.TitleByPerson(id) })}
	})
	s := r.create(t.TempDir())
	if status := r.rename(s.ID, "Login bug"); status != http.StatusNoContent {
		t.Fatalf("rename = %d, want 204", status)
	}
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "fix it"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "the run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	testkit.Eventually(t, "not running", func() bool { return !r.session(s.ID).Running })
	var answer string
	for _, event := range r.storedOf(s.ID) {
		if e, ok := event.(core.ToolResultCommitted); ok && e.CallID == "c1" {
			if e.Status != models.ToolResultStatusOK {
				t.Fatalf("update_session answered %s, want ok", e.Status)
			}
			answer = models.TextOf(e.Message)
		}
	}
	if want := "Noted. The person named this conversation, so your title is not shown."; answer != want {
		t.Errorf("the Agent was told %q, want %q", answer, want)
	}
	if got := r.session(s.ID).Title; got != "Login bug" {
		t.Errorf("listed title = %q, want the person's", got)
	}
}

// Shutdown pending metadata flush skips recreated Records and preserves remote
// person renames.
func TestStoreAllLeftSkipsSupersededAndRecreatedRecords(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	of := func(at time.Time, title, by string) facts {
		return facts{createdAt: at}.with(map[string]string{contract.SessionTitle: title, contract.SessionTitleBy: by}, nil)
	}
	pending := of(t0, "Initial", "")
	pending = pending.with(pending.stored, map[string]string{contract.SessionTitle: "Agent guess", contract.SessionNotified: metadataTrue})
	for what, c := range map[string]struct {
		stored facts
		want   string
		left   int
	}{
		"a Record made anew":      {of(t0.Add(time.Second), "", ""), "", 0},
		"the title as it was":     {of(t0, "Initial", ""), "Agent guess", 2},
		"no title":                {of(t0, "", ""), "Agent guess", 2},
		"a title of the person":   {of(t0, "Human title", contract.TitleByPerson), "", 1},
		"a newer title elsewhere": {of(t0, "Newer agent", ""), "", 1},
	} {
		if got := pending.leftFor(c.stored); got[contract.SessionTitle] != c.want || len(got) != c.left {
			t.Errorf("with %s stored %v is left, want the title %q and %d keys", what, got, c.want, c.left)
		}
	}

	// End-to-end: storeAllLeft does not clobber a person rename in the store.
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	s := r.create("ws")
	if status := r.rename(s.ID, "Person kept"); status != http.StatusNoContent {
		t.Fatalf("rename = %d", status)
	}
	if _, ok := r.h.sessions.factsOf(s.ID); !ok {
		t.Fatal("the renamed Session has no cached facts to change")
	}
	r.h.sessions.changeFacts(s.ID, func(f *facts) {
		*f = f.with(map[string]string{contract.SessionTitle: "Person kept"}, map[string]string{contract.SessionTitle: "Stale agent title"})
	})
	if err := r.h.storeAllLeft(t.Context()); err != nil {
		t.Fatalf("storeAllLeft: %v", err)
	}
	if got := r.metadata(s.ID)[contract.SessionTitle]; got != "Person kept" {
		t.Fatalf("stored title after shutdown flush = %q, want Person kept", got)
	}
}
