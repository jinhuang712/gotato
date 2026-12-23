package harness

import (
	"net/http"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// listedEnd runs a prompt and returns how the list says the Run ended, from
// the first list that shows the Session at rest.
func (r *rig) listedEnd(id, text string) contract.LastRun {
	r.t.Helper()
	if status, code := r.prompt(id, contract.Prompt{Text: text}); status != http.StatusAccepted {
		r.t.Fatalf("prompt %q = %d %s", text, status, code)
	}
	var last *contract.LastRun
	testkit.Eventually(r.t, "the Run to end", func() bool {
		s := r.session(id)
		last = s.Last
		return !s.Running
	})
	if last == nil {
		r.t.Fatalf("the Session of %q is listed at rest with no Last", text)
	}
	return *last
}

// The first list that shows a Session at rest says how its Run ended, and so
// does a Daemon started later on the same files. A fork has none of its own.
func TestTheListSaysHowTheLastRunEnded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	model := testkit.NewFakeModel(testkit.Text("\n  All done.\n"), testkit.Text("Again."))
	r := newRig(t, model, func(cfg *testConfig) { cfg.DataDir = dir })
	s := r.create(t.TempDir())
	if s.Last != nil {
		t.Errorf("a Session with no Run lists %+v", s.Last)
	}
	first, second := r.listedEnd(s.ID, "go"), r.listedEnd(s.ID, "and again")
	if first.Status != "completed" || first.Reply != "All done." || first.Error != "" || !first.EndedAt.After(first.StartedAt) {
		t.Errorf("the first Run is listed as %+v", first)
	}
	if second.Reply != "Again." || !second.EndedAt.After(first.EndedAt) {
		t.Errorf("the second Run is listed as %+v", second)
	}
	if fork := r.fork(s.ID, ""); r.session(fork.ID).Last != nil {
		t.Errorf("the fork lists %+v", r.session(fork.ID).Last)
	}
	model.Err = models.ErrorOf(models.CodeModelFailure, "the provider is down")
	if failed := r.listedEnd(s.ID, "once more"); failed.Status != "failed" || failed.Error != string(models.CodeModelFailure) || failed.Reply != "" {
		t.Errorf("a failed Run is listed as %+v", failed)
	}
	want := *r.session(s.ID).Last
	if err := r.h.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	later := newRig(t, testkit.NewFakeModel(), func(cfg *testConfig) { cfg.DataDir = dir })
	if got := later.session(s.ID).Last; got == nil || got.Status != want.Status || !got.EndedAt.Equal(want.EndedAt) {
		t.Errorf("a later Daemon lists %+v, want %+v", got, want)
	}
}

// A Run that a killed Daemon left unfinished is listed as interrupted, with
// the last text the model wrote in it, once the Session is settled.
func TestAKilledRunIsListedAsInterrupted(t *testing.T) {
	t.Parallel()
	dir, id := t.TempDir(), "killed"
	head := core.NewHeader(models.SessionID(id), "run-1", 1)
	seed(t, dir, id,
		core.RunStarted{Header: head},
		core.MessageCommitted{Header: head, Message: models.UserMessage("go"), Source: "prompt"},
		core.ReplyEnded{Header: head, Message: models.Message{ID: "m1", RunID: "run-1", Role: models.RoleAssistant,
			Parts:     []models.ContentPart{{Kind: models.ContentKindText, Text: "Looking at it."}},
			ToolCalls: []models.ToolCall{{ID: "c1", ToolID: contract.ToolBash, Arguments: []byte(`{}`)}}}},
		core.ToolStarted{Header: head, MessageID: "m1", CallID: "c1", ToolID: contract.ToolBash})
	r := newRig(t, testkit.NewFakeModel(), func(cfg *testConfig) { cfg.DataDir = dir })
	r.do(http.MethodGet, path(contract.RuntimeRouteContext, id), nil, nil)
	if last := r.session(id).Last; last == nil || last.Status != "failed" || last.Error != contract.CauseInterrupted || last.Reply != "Looking at it." {
		t.Errorf("the list says %+v, want the interrupted Run", last)
	}
}
