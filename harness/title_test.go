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

// A title given while a Run goes reaches the list and the store before it ends.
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
	if status := r.rename(s.ID, "Named while running"); status != http.StatusNoContent {
		t.Fatalf("rename = %d, want 204", status)
	}
	if got := r.session(s.ID).Title; got != "Named while running" {
		t.Errorf("listed title during the run = %q", got)
	}
	meta := r.metadata(s.ID)
	if meta[contract.SessionTitle] != "Named while running" || meta[contract.SessionTitleBy] != contract.TitleByPerson {
		t.Fatalf("stored metadata during the Run = %v", meta)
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
	select {
	case <-waiting:
	case <-time.After(testkit.HangLimit):
		t.Fatal("the Run did not reach the second model call")
	}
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

// The person's title stays to be stored when the Agent's write of the same
// title ends after the person renamed: that write did not say the person
// gave it.
func TestTheAgentsWriteOfATitleLeavesThePersonsToStore(t *testing.T) {
	t.Parallel()
	h := &Harness{sessions: newFactsCache()}
	h.sessions.reset("s", facts{reported: "Fix login", byPerson: true})
	h.stored("s", map[string]string{contract.SessionTitle: "Fix login"})
	if f, _ := h.sessions.get("s"); f.reported != "Fix login" {
		t.Errorf("the person's title waits as %q after the Agent's write of it, want %q", f.reported, "Fix login")
	}
	h.stored("s", map[string]string{contract.SessionTitle: "Fix login", contract.SessionTitleBy: contract.TitleByPerson})
	if f, _ := h.sessions.get("s"); f.reported != "" || f.title != "Fix login" {
		t.Errorf("after the person's write the facts are %+v, want the title stored", f)
	}

	// A concurrent refresh seeing the matching agent-authored title must keep
	// the person's pending rename until the store records TitleByPerson.
	h.sessions.reset("s2", facts{title: "Fix login", reported: "Fix login", byPerson: true})
	afterAgent := h.remember("s2", facts{title: "Fix login", byPerson: false})
	if afterAgent.reported != "Fix login" || !afterAgent.byPerson {
		t.Errorf("remember dropped pending person rename: %+v", afterAgent)
	}
	afterPerson := h.remember("s2", facts{title: "Fix login", byPerson: true})
	if afterPerson.reported != "" || !afterPerson.byPerson {
		t.Errorf("remember did not clear stored person rename: %+v", afterPerson)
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
		if got := firstLine(c.text); got != c.want {
			t.Errorf("firstLine(%q) = %q, want %q", c.text, got, c.want)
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
func TestStoreTitlesLeftSkipsSupersededAndRecreatedRecords(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	pending := pendingUpdate{
		update:    map[string]string{contract.SessionTitle: "Agent guess"},
		createdAt: t0,
		baseTitle: "Initial",
	}
	// Recreated Record (different CreatedAt) discards everything.
	if got := pending.filterFor(facts{createdAt: t0.Add(time.Second)}); got != nil {
		t.Fatalf("recreated record filter = %v, want nil", got)
	}
	// A Run that went on with the same title keeps the update.
	if got := pending.filterFor(facts{createdAt: t0, runs: 1, title: "Initial"}); got[contract.SessionTitle] != "Agent guess" {
		t.Fatalf("same title filter = %v, want the Agent's title", got)
	}
	// Remote person rename drops the Agent's title.
	if got := pending.filterFor(facts{createdAt: t0, runs: 1, title: "Human title", byPerson: true}); got != nil {
		t.Fatalf("remote person rename filter = %v, want nil", got)
	}
	// So does a newer remote title.
	if got := pending.filterFor(facts{createdAt: t0, runs: 2, title: "Newer agent"}); got != nil {
		t.Fatalf("superseded remote filter = %v, want nil", got)
	}

	// End-to-end: storeTitlesLeft does not clobber a person rename in the store.
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	s := r.create("ws")
	if status := r.rename(s.ID, "Person kept"); status != http.StatusNoContent {
		t.Fatalf("rename = %d", status)
	}
	if _, ok := r.h.sessions.get(s.ID); !ok {
		t.Fatal("the renamed Session has no cached facts to change")
	}
	r.h.sessions.update(s.ID, func(f *facts) { f.reported, f.byPerson = "Stale agent title", false })
	if err := r.h.storeTitlesLeft(t.Context()); err != nil {
		t.Fatalf("storeTitlesLeft: %v", err)
	}
	if got := r.metadata(s.ID)[contract.SessionTitle]; got != "Person kept" {
		t.Fatalf("stored title after shutdown flush = %q, want Person kept", got)
	}
}
