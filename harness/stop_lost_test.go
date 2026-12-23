package harness

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// completes sends a prompt and waits until its Run, the Session's nth to
// complete, let the Session go.
func (r *rig) completes(id string, p contract.Prompt, nth int) {
	r.t.Helper()
	if status, code := r.prompt(id, p); status != http.StatusAccepted {
		r.t.Fatalf("prompt %q = %d %s", p.Text, status, code)
	}
	testkit.Eventually(r.t, "a completed run", func() bool { return r.runsEnded(id, core.RunStatusCompleted) == nth })
	testkit.Eventually(r.t, "not running", func() bool { return !r.session(id).Running })
}

// A stopped Run whose Daemon was killed before it wrote the notice is told
// by the next Daemon once, at the Session's first prompt and not before:
// reading the Session writes nothing.
func TestAStopWhoseNoticeWasLostIsToldByTheNextDaemon(t *testing.T) {
	t.Parallel()
	const id = "killed"
	dir, head := t.TempDir(), core.NewHeader(id, "run-1", 1)
	seed(t, dir, id,
		core.RunStarted{Header: head},
		core.MessageCommitted{Header: head, Message: models.UserMessage("first"), Source: "prompt"},
		core.RunEnded{Header: head, Status: core.RunStatusCanceled})
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"))
	r := newRig(t, model, func(cfg *testConfig) { cfg.DataDir = dir })
	before := len(r.storedOf(id))
	r.do(http.MethodGet, path(contract.RuntimeRouteContext, id), nil, nil)
	if after := len(r.storedOf(id)); after != before {
		t.Errorf("reading the Session wrote %d Events", after-before)
	}
	r.completes(id, contract.Prompt{Text: "second"}, 1)
	toldOnce(t, model)
	r.completes(id, contract.Prompt{Text: "third"}, 2)
	if n := r.stopNotices(id); n != 1 {
		t.Errorf("the Record holds %d notices of the stopped Run, want 1", n)
	}
}

// A Run that its Daemon's own end stopped is told by the next Daemon once.
func TestARunTheDaemonsEndStoppedIsToldOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	onDir := func(cfg *testConfig) { cfg.DataDir = dir }
	first, release := blocked(testkit.Text("half"))
	defer release()
	r := newRig(t, first, onDir)
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return first.Calls() == 1 })
	ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
	defer cancel()
	if err := r.h.Close(ctx); err != nil {
		t.Fatal(err)
	}
	next := testkit.NewFakeModel(testkit.Text("done"))
	again := newRig(t, next, onDir)
	if n := again.runsEnded(s.ID, core.RunStatusCanceled); n != 1 {
		t.Fatalf("%d Runs ended as canceled, want 1", n)
	}
	again.completes(s.ID, contract.Prompt{Text: "second"}, 1)
	toldOnce(t, next)
}

// A notice a stopped Daemon did write is not written again by the next one.
func TestAStopAlreadyToldIsNotToldAgainByTheNextDaemon(t *testing.T) {
	t.Parallel()
	const id = "told"
	dir, head := t.TempDir(), core.NewHeader(id, "run-1", 1)
	seed(t, dir, id,
		core.RunStarted{Header: head},
		core.MessageCommitted{Header: head, Message: models.UserMessage("first"), Source: "prompt"},
		core.RunEnded{Header: head, Status: core.RunStatusCanceled},
		core.NoticeQueued{Header: core.NewHeader(id, "", 0), MessageID: "n1", NoticeKind: stoppedKind, Source: models.NoticeSourceService, Text: stoppedText})
	model := testkit.NewFakeModel(testkit.Text("one"))
	r := newRig(t, model, func(cfg *testConfig) { cfg.DataDir = dir })
	r.completes(id, contract.Prompt{Text: "second"}, 1)
	toldOnce(t, model)
}

// A prompt refused because its notice was refused leaves nothing that Close
// waits for.
func TestAPromptWhoseNoticeIsRefusedDoesNotHoldClose(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("one")), nil)
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.h.office = postoffice.New(func(context.Context, host.NoticeRequest) (host.NoticeResult, error) {
		return host.NoticeResult{}, host.ErrBusy
	})
	status, code := r.prompt(s.ID, contract.Prompt{Text: "second", Model: "anthropic/claude-sonnet-5-5"})
	if status != http.StatusConflict {
		t.Fatalf("prompt = %d %s, want the refusal of its notice", status, code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := r.h.Close(ctx); err != nil {
		t.Errorf("Close after the refusal: %v", err)
	}
}
