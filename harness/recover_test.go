package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// seed writes a Session into the store of dataDir as an Instance that
// stops without a word: the Events end as it left them, and it never
// releases the Session.
func seed(t *testing.T, dataDir, id string, events ...core.Event) {
	t.Helper()
	files, err := store.NewFileStore(filepath.Join(dataDir, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	writes(t, seedIn(t, files, id, nil), events...)
}

// seedIn makes a Session in records for an Instance that is gone, with metadata
// beside the workspace, and returns its writer.
func seedIn(t *testing.T, records store.Records, id string, metadata map[string]string) *store.Writer {
	t.Helper()
	rec := record.New(record.WithID(id), record.WithMetadata(joined(metadata, map[string]string{contract.SessionWorkspace: t.TempDir()})))
	writer, err := store.CreateWriter(context.Background(), records, rec, "stopped")
	if err != nil {
		t.Fatal(err)
	}
	return writer
}

// writes stores events through writer, which keeps the Session.
func writes(t *testing.T, writer *store.Writer, events ...core.Event) {
	t.Helper()
	for _, e := range events {
		writer.Record().Emit(t.Context(), e)
	}
	if err := writer.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// storedOf reads every stored Event of a Session.
func (r *rig) storedOf(id string) []core.Event {
	r.t.Helper()
	events, err := r.h.Runner().Events(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return events
}

// waited is the message that was put into the queue of the Session's Run as id,
// as the Event that says so holds it.
func (r *rig) waited(session, id string) wording.Said {
	r.t.Helper()
	for _, event := range r.storedOf(session) {
		if queued, ok := event.(core.MessageQueued); ok && string(queued.Message.ID) == id {
			return wording.Read(queued.Message)
		}
	}
	r.t.Fatalf("no message_queued for %q", id)
	return wording.Said{}
}

// resultsOf returns the stored results of the Session's tool calls, by call.
func resultsOf(events []core.Event) map[models.ToolCallID][]models.ToolResult {
	out := map[models.ToolCallID][]models.ToolResult{}
	for _, e := range events {
		if c, ok := e.(core.ToolResultCommitted); ok && c.Message.ToolResult != nil {
			out[c.CallID] = append(out[c.CallID], *c.Message.ToolResult)
		}
	}
	return out
}

// A title the Agent reported in a Run that a killed Daemon left running is
// stored when a Daemon first reads the Session, and the list then shows it.
func TestATitleReportedBeforeAKillIsStoredWhenTheSessionIsSettled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	head := core.NewHeader("killed", "run-1", 1)
	title := models.ToolCall{ID: "c1", ToolID: contract.ToolUpdateSession, Arguments: []byte(`{"title":"Fix login"}`)}
	result := models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK}
	sleep := models.ToolCall{ID: "c2", ToolID: contract.ToolBash, Arguments: []byte(`{"command":"sleep 60"}`)}
	seed(t, dir, "killed",
		core.RunStarted{Header: head},
		core.MessageCommitted{Header: head, Message: models.UserMessage("first words"), Source: "prompt"},
		core.ReplyEnded{Header: head, Message: models.Message{ID: "m1", RunID: "run-1", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{title}}},
		core.ToolResultCommitted{Header: head, CallID: "c1", Status: models.ToolResultStatusOK,
			Message: models.Message{ID: "m2", RunID: "run-1", Role: models.RoleToolResult, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "Noted."}}, ToolResult: &result}},
		core.ReplyEnded{Header: head, Message: models.Message{ID: "m3", RunID: "run-1", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{sleep}}},
		core.ToolStarted{Header: head, MessageID: "m3", CallID: "c2", ToolID: contract.ToolBash})

	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(c *testConfig) { c.DataDir = dir })
	if got := r.session("killed").Title; got != "" {
		t.Fatalf("the Session is listed as %q before it is read, want no title", got)
	}
	r.do(http.MethodGet, path(contract.RuntimeRouteContext, "killed"), nil, nil)
	if got := r.metadata("killed")[contract.SessionTitle]; got != "Fix login" {
		t.Errorf("stored title = %q, want the title the Agent reported", got)
	}
	if got := r.session("killed").Title; got != "Fix login" {
		t.Errorf("listed title = %q, want the title the Agent reported", got)
	}
}

// A Session a stopped Daemon left in a tool call is settled when a Daemon
// first reads it: the Run ends as interrupted, and the call that ran and the one
// that never started each get one stored result, which says so. A second read,
// and a new Daemon, write nothing more. A Session whose Run ended before its
// Daemon stopped is only claimed and given back, once.
func TestAStoppedDaemonsSessionIsSettledOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	head := core.NewHeader("crashed", "run-1", 1)
	calls := []models.ToolCall{{ID: "c1", ToolID: contract.ToolBash, Arguments: []byte(`{"command":"sleep 60"}`)}, {ID: "c2", ToolID: contract.ToolRead, Arguments: []byte(`{"path":"a"}`)}}
	seed(t, dir, "crashed",
		core.RunStarted{Header: head},
		core.MessageCommitted{Header: head, Message: models.UserMessage("wait"), Source: "prompt"},
		core.ReplyEnded{Header: head, Message: models.Message{ID: "m1", RunID: "run-1", Role: models.RoleAssistant, ToolCalls: calls}},
		core.ToolStarted{Header: head, MessageID: "m1", CallID: "c1", ToolID: contract.ToolBash})
	cleanHead := core.NewHeader("clean", "run-2", 1)
	seed(t, dir, "clean", core.RunStarted{Header: cleanHead}, core.RunEnded{Header: cleanHead, Status: core.RunStatusCompleted})

	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(c *testConfig) { c.DataDir = dir })
	cleanBefore := len(r.storedOf("clean"))
	for range 2 {
		r.do(http.MethodGet, path(contract.RuntimeRouteContext, "crashed"), nil, nil)
		r.do(http.MethodGet, path(contract.RuntimeRouteContext, "clean"), nil, nil)
	}
	settled := r.storedOf("crashed")
	results := resultsOf(settled)
	if len(results) != 2 || len(results["c1"]) != 1 || len(results["c2"]) != 1 {
		t.Fatalf("stored results = %+v, want one for each open call", results)
	}
	if ran, waited := results["c1"][0], results["c2"][0]; !ran.Executed || ran.SafeError != record.StoppedToolResult || waited.Executed {
		t.Errorf("stored results = %+v and %+v, want c1 stopped and c2 not run", ran, waited)
	} else if ran.Code != contract.CauseInterrupted || waited.Code != contract.CauseInterrupted {
		t.Errorf("stored results carry the codes %q and %q, want both interrupted", ran.Code, waited.Code)
	}
	if n := r.runsEnded("crashed", core.RunStatusFailed); n != 1 {
		t.Errorf("the interrupted Run ended %d times", n)
	}
	if left := r.storedOf("clean")[cleanBefore:]; len(left) != 2 || left[0].Kind() != core.EventKindSessionClaimed || left[1].Kind() != core.EventKindSessionReleased {
		t.Errorf("the clean Session was given %v, want it claimed and released", left)
	}

	again := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(c *testConfig) { c.DataDir = dir })
	again.do(http.MethodGet, path(contract.RuntimeRouteContext, "crashed"), nil, nil)
	if n := len(again.storedOf("crashed")); n != len(settled) {
		t.Errorf("a new Daemon wrote %d more Events into the settled Session", n-len(settled))
	}
}

type blockingLoadRecords struct {
	store.Records

	blockID string
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingLoadRecords) Load(ctx context.Context, id string) (record.Loaded, error) {
	if id == b.blockID {
		b.once.Do(func() { close(b.entered) })
		select {
		case <-b.release:
		case <-ctx.Done():
			return record.Loaded{}, ctx.Err()
		}
	}
	return b.Records.Load(ctx, id)
}

// Settling one Session on a slow store does not hold a global lock that blocks
// settling unrelated Sessions.
func TestSettleConcurrentDifferentSessionsDoNotBlockEachOther(t *testing.T) {
	t.Parallel()
	mem := store.NewMemoryStore()
	blocked := &blockingLoadRecords{
		Records: mem,
		blockID: "slow-a",
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	var releaseOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(blocked.release) }) }
	defer unlock()
	shared := store.Store{
		Records:  splitRecords{records: blocked, lister: mem},
		Liveness: splitLiveness{liveness: mem},
	}
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(cfg *testConfig) {
		cfg.DataDir = ""
		cfg.Store = shared
	})

	doneA := make(chan struct{})
	go func() {
		defer close(doneA)
		r.h.settle(t.Context(), "slow-a")
	}()
	testkit.Receive(t, "settle(slow-a) to reach Load", blocked.entered)

	doneB := make(chan struct{})
	go func() {
		defer close(doneB)
		r.h.settle(t.Context(), "fast-b")
	}()
	testkit.Receive(t, "settle(fast-b) to go past slow-a", doneB)
	unlock()
	<-doneA
}

// Crash settlement runs through host.Runner.Settle under the Runner's own
// Instance identity (never the post-close "-recover" bypass), and keeps a
// person-given title intact even if the crashed Run reported a different title.
func TestCrashSettlementRunsThroughRunnerAndKeepsPersonTitle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := context.Background()
	files, err := store.NewFileStore(filepath.Join(dir, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	rec := record.New(
		record.WithID("named"),
		record.WithMetadata(map[string]string{
			contract.SessionWorkspace: t.TempDir(),
			contract.SessionTitle:     "Person Title",
			contract.SessionTitleBy:   contract.TitleByPerson,
		}),
	)
	writer, err := store.CreateWriter(ctx, files, rec, "stopped")
	if err != nil {
		t.Fatal(err)
	}
	head := core.NewHeader("named", "run-1", 1)
	title := models.ToolCall{ID: "c1", ToolID: contract.ToolUpdateSession, Arguments: []byte(`{"title":"Agent Title"}`)}
	result := models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK}
	rec.Emit(t.Context(), core.RunStarted{Header: head})
	rec.Emit(t.Context(), core.ReplyEnded{Header: head, Message: models.Message{ID: "m1", RunID: "run-1", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{title}}})
	rec.Emit(t.Context(), core.ToolResultCommitted{Header: head, CallID: "c1", Status: models.ToolResultStatusOK,
		Message: models.Message{ID: "m2", RunID: "run-1", Role: models.RoleToolResult, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "Noted."}}, ToolResult: &result}})
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(c *testConfig) { c.DataDir = dir })
	r.do(http.MethodGet, path(contract.RuntimeRouteContext, "named"), nil, nil)

	if got := r.metadata("named")[contract.SessionTitle]; got != "Person Title" {
		t.Fatalf("stored title = %q, want %q", got, "Person Title")
	}
	var lastClaim core.SessionClaimed
	for _, e := range r.storedOf("named") {
		if claimed, ok := e.(core.SessionClaimed); ok {
			lastClaim = claimed
		}
	}
	if lastClaim.Instance != r.h.Runner().Instance() {
		t.Fatalf("settlement claim instance = %q, want runner instance %q", lastClaim.Instance, r.h.Runner().Instance())
	}
}

type hookLoadRecords struct {
	store.Records

	onLoad func(id string)
}

func (h *hookLoadRecords) Load(ctx context.Context, id string) (record.Loaded, error) {
	loaded, err := h.Records.Load(ctx, id)
	if err == nil && h.onLoad != nil {
		h.onLoad(id)
	}
	return loaded, err
}

// A remote human rename that commits after syncSettledTitle loads a crashed
// Session causes its CAS write to abort instead of overwriting the human title.
func TestSyncSettledTitleRefusesToOverwriteConcurrentHumanRename(t *testing.T) {
	t.Parallel()
	mem := store.NewMemoryStore()
	ctx := t.Context()
	rec := record.New(record.WithID("race-title"), record.WithMetadata(map[string]string{contract.SessionWorkspace: "ws"}))
	w, err := store.CreateWriter(ctx, mem, rec, "stopped")
	if err != nil {
		t.Fatal(err)
	}
	head := core.NewHeader("race-title", "run-1", 1)
	call := models.ToolCall{ID: "c1", ToolID: contract.ToolUpdateSession, Arguments: []byte(`{"title":"Agent Title"}`)}
	res := models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK}
	rec.Emit(t.Context(), core.RunStarted{Header: head})
	rec.Emit(t.Context(), core.ReplyEnded{Header: head, Message: models.Message{ID: "m1", RunID: "run-1", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{call}}})
	rec.Emit(t.Context(), core.ToolResultCommitted{Header: head, CallID: "c1", Status: models.ToolResultStatusOK,
		Message: models.Message{ID: "m2", RunID: "run-1", Role: models.RoleToolResult, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}, ToolResult: &res}})
	if err := w.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	var once sync.Once
	hooked := &hookLoadRecords{Records: mem}
	shared := store.Store{Records: splitRecords{records: hooked, lister: mem}, Liveness: splitLiveness{liveness: mem}}
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(cfg *testConfig) {
		cfg.DataDir = ""
		cfg.Store = shared
	})
	if settled, err := r.h.Runner().Settle(ctx, "race-title"); err != nil || !settled {
		t.Fatalf("Settle = %v, %v", settled, err)
	}
	hooked.onLoad = func(id string) {
		if id != "race-title" {
			return
		}
		once.Do(func() {
			// Simulate a remote Instance committing a human rename right after Load.
			rw, openErr := store.OpenWriter(ctx, mem, id, "remote-pod")
			if openErr == nil {
				rw.Record().Set(contract.SessionTitle, "Human Title")
				rw.Record().Set(contract.SessionTitleBy, contract.TitleByPerson)
				_ = rw.Release(ctx)
			}
		})
	}
	r.h.syncSettledTitle(ctx, "race-title")
	meta := r.metadata("race-title")
	if meta[contract.SessionTitle] != "Human Title" || meta[contract.SessionTitleBy] != contract.TitleByPerson {
		t.Fatalf("metadata after race = %v, want Human Title by person", meta)
	}
}

// A Daemon whose Liveness row expired under a Run, as while the Mac slept,
// writes under a new name from then on, and the end of that Run is not stored.
// The Daemon ends it then, though it had settled the Session before, and nobody
// has to ask.
func TestARunThatOutlivedItsDaemonsNameIsEnded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	model, release := blocked(testkit.Text("ok"))
	defer release()
	r := newRig(t, model, func(c *testConfig) {
		// The name goes when the test takes it. A shorter TTL also ends on a busy machine, before the model is called.
		c.DataDir, c.Heartbeat = dir, host.Heartbeat{TTL: 3 * time.Second, Wait: 100 * time.Millisecond}
	})
	id := r.create(t.TempDir()).ID
	r.do(http.MethodGet, path(contract.RuntimeRouteContext, id), nil, nil)
	if status, code := r.prompt(id, contract.Prompt{Text: "work"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return model.Calls() == 1 })
	before := r.h.Runner().Instance()
	testkit.Eventually(t, "another name", func() bool {
		expireInstances(t, dir)
		return r.h.Runner().Instance() != before
	})
	release()
	testkit.Eventually(t, "the end of the Run", func() bool { return r.runsEnded(id, core.RunStatusFailed) == 1 })
}

// A Daemon that cannot write its Liveness row, as with a full disk, stores
// neither the end of a Run nor the settling of it. It settles the Session once it
// can write again, and nobody has to ask.
func TestARunThatEndedWhileTheDaemonCouldNotWriteIsEnded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	model, release := blocked(testkit.Text("ok"))
	defer release()
	r := newRig(t, model, func(c *testConfig) {
		c.DataDir, c.Heartbeat = dir, host.Heartbeat{TTL: 3 * time.Second, Wait: 100 * time.Millisecond}
	})
	id := r.create(t.TempDir()).ID
	if status, code := r.prompt(id, contract.Prompt{Text: "work"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return model.Calls() == 1 })
	// A file where the folder of the rows was refuses them to every user, root among them.
	rows := filepath.Join(dir, "sessions", ".instances")
	if err := errors.Join(os.Rename(rows, rows+".away"), os.WriteFile(rows, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "the row to lapse", r.h.Runner().Lapsed)
	release()
	testkit.Eventually(t, "the Run to be over", func() bool { return !r.h.isAdmitted(id) })
	// The first try to settle the Session is refused as the end of the Run was.
	testkit.Eventually(t, "a wait to settle the Session", func() (waits bool) {
		r.h.sessions.read(id, func(e *sessionEntry) { waits = e.waiting })
		return waits
	})
	if err := os.Remove(rows); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "the end of the Run", func() bool { return r.runsEnded(id, core.RunStatusFailed) == 1 })
}

// expireInstances sets the Liveness rows below dataDir to have expired.
func expireInstances(t *testing.T, dataDir string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dataDir, "sessions", ".instances", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		if row["expires"] == nil {
			t.Fatalf("the row %s has no expires", raw)
		}
		row["expires"] = time.Now().Add(-time.Hour)
		if raw, err = json.Marshal(row); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
