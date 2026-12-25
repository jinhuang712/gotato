package harness

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// Multi-instance cache coherence: podB refreshes facts before Fork/Rename when
// podA mutated the Session, and re-settles a Session that later crashed on
// another instance even if podB had settled it earlier.
func TestMultiInstanceCacheCoherenceAndResettle(t *testing.T) {
	t.Parallel()
	shared := newSplitStore()
	podA := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("ok")), nil)
	podB := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("ok")), nil)

	ctx := t.Context()
	s, err := podA.client.NewSession(ctx, contract.NewSession{Workspace: "ws-1"})
	if err != nil {
		t.Fatal(err)
	}
	// Warm podB's caches (facts + settled) on the initial state.
	if _, err := podB.client.Context(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := podB.client.Sessions(ctx); err != nil {
		t.Fatal(err)
	}

	// podA renames the Session while podB holds the old cached title.
	if err := podA.client.Rename(ctx, s.ID, "Title From A"); err != nil {
		t.Fatal(err)
	}
	forked, err := podB.client.Fork(ctx, s.ID, contract.Fork{})
	if err != nil {
		t.Fatal(err)
	}
	if forked.Title != "Title From A (fork)" {
		t.Errorf("forked title on podB = %q, want %q", forked.Title, "Title From A (fork)")
	}

	// Simulate another pod crashing mid-Run on s AFTER podB already marked s settled once.
	writer, err := store.OpenWriter(ctx, shared.Records, s.ID, "crashed-pod-2")
	if err != nil {
		t.Fatal(err)
	}
	head := core.NewHeader(models.SessionID(s.ID), "run-crash", 1)
	writer.Record().Emit(t.Context(), core.RunStarted{Header: head})
	writer.Record().Emit(t.Context(), core.MessageCommitted{Header: head, Message: models.UserMessage("boom"), Source: "prompt"})
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	// podB must re-settle the crashed Run despite having settled s earlier.
	if _, err := podB.client.Context(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	rec, err := store.Open(ctx, shared.Records, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs := rec.Runs()
	if len(runs) == 0 || runs[len(runs)-1].Status != core.RunStatusFailed {
		t.Fatalf("runs after podB re-settle = %+v, want last run failed/interrupted", runs)
	}
	if _, held := rec.Holder(); held {
		t.Error("crashed session still held after podB re-settle")
	}
}

// A refused TCP dial to a live remote writer must return 409 not_writer
// (never fall back locally), and takeOver / Close must never claim or
// interrupt a live remote Run.
func TestRefusedForwardAndTakeOverNeverInterruptLiveRun(t *testing.T) {
	t.Parallel()
	shared := newSplitStore()
	unreachable := closedLoopbackURL(t)
	mA := streamModel{says: make(chan models.ModelEvent, 4)}
	podA, err := New(Config{
		Store:   shared,
		Address: unreachable,
		Models:  &memoryModels{key: "k", defaultModel: "db/model-1", model: mA},
	})
	if err != nil {
		t.Fatalf("podA New: %v", err)
	}
	t.Cleanup(func() { _ = podA.Close(context.Background()) })

	allowAll := func(string) bool { return true }
	podB := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("b")), allowAll)

	ctx := t.Context()
	s, err := podB.client.NewSession(ctx, contract.NewSession{Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := podA.startRun(ctx, s.ID, byPerson(contract.Prompt{Text: "stay alive"}), nil); err != nil {
		t.Fatalf("podA startRun: %v", err)
	}
	testkit.Eventually(t, "podA holds live claim", func() bool {
		_, ok, _ := podB.h.writerElsewhere(ctx, s.ID)
		return ok
	})

	// Rename hitting podB when dial to podA is refused must answer 409 not_writer.
	err = podB.client.Rename(ctx, s.ID, "Should Not Claim")
	var ce *client.Error
	if !errors.As(err, &ce) || ce.Status != http.StatusConflict || ce.Code != string(host.CodeNotWriter) || ce.Writer != unreachable {
		t.Fatalf("Rename on refused dial = %v, want 409 not_writer writer=%s", err, unreachable)
	}

	// Direct takeOver on podB must refuse to claim podA's live Record.
	if err := podB.h.takeOver(ctx, s.ID, func(*record.Record) error { return nil }, func(rec *record.Record) { rec.Set("bad", "1") }); !errors.Is(err, errHolderAlive) {
		t.Fatalf("takeOver on live remote run = %v, want errHolderAlive", err)
	}

	// PodA's Run must still be alive and finish cleanly when released.
	mA.say("still running")
	mA.says <- models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}
	close(mA.says)
	testkit.Eventually(t, "podA finishes cleanly without interruption", func() bool {
		rec, err := store.Open(ctx, shared.Records, s.ID)
		if err != nil {
			return false
		}
		runs := rec.Runs()
		return len(runs) == 1 && runs[0].Status == core.RunStatusCompleted
	})
}

type twoModelAdapter struct {
	factoryModels

	models map[string]models.Model
}

func (m *twoModelAdapter) Catalog() contract.Catalog {
	return contract.Catalog{
		KeySet:        true,
		DefaultModel:  "db/model-1",
		DefaultEffort: "",
	}
}

func (m *twoModelAdapter) Choose(id, effort string) (model, chosen string, err error) {
	if _, ok := m.models[id]; !ok {
		return "", "", nil
	}
	return id, effort, nil
}

func (m *twoModelAdapter) Model(id, _ string) models.Model { return m.models[id] }

// An idle Session created with a non-default model/effort on podA can be
// inspected (/context) and compacted (/compact) on podB, and search agrees
// with listing on remote Running state.
func TestCrossInstanceNonDefaultProfileAndSearchRunning(t *testing.T) {
	t.Parallel()
	shared := newSplitStore()
	m1 := testkit.NewFakeModel(testkit.Text("ok"))
	m2 := streamModel{says: make(chan models.ModelEvent, 8)}
	adapterA := &twoModelAdapter{models: map[string]models.Model{"db/model-1": m1, "db/model-2": m2}}
	adapterB := &twoModelAdapter{models: map[string]models.Model{"db/model-1": m1, "db/model-2": testkit.NewFakeModel(testkit.Text("recap"))}}

	mkNode := func(ad Models) *client.Client {
		var h *Harness
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.Handler().ServeHTTP(w, r) }))
		t.Cleanup(srv.Close)
		var err error
		h, err = New(Config{Store: shared, Address: srv.URL, Models: ad})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close(context.Background()) })
		return client.New(client.Config{BaseURL: srv.URL})
	}
	cliA := mkNode(adapterA)
	cliB := mkNode(adapterB)

	ctx := t.Context()
	s, err := cliA.NewSession(ctx, contract.NewSession{Workspace: "ws", Model: "db/model-2", Effort: "low"})
	if err != nil {
		t.Fatalf("NewSession with non-default profile: %v", err)
	}
	// Idle Session with non-default profile on podB: /context and /compact succeed.
	if _, err := cliB.Context(ctx, s.ID); err != nil {
		t.Fatalf("podB Context on idle non-default profile: %v", err)
	}
	if err := cliB.Compact(ctx, s.ID); err != nil {
		t.Fatalf("podB Compact on idle non-default profile: %v", err)
	}

	// While podA runs a prompt containing "pineapple", podB's search reports Running == true.
	if err := cliA.Prompt(ctx, s.ID, contract.Prompt{Text: "pineapple express"}); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "podB search shows Running == true", func() bool {
		res, err := cliB.Search(ctx, contract.SearchQuery{Text: "pineapple"})
		return err == nil && len(res.Sessions) == 1 && res.Sessions[0].Session.Running
	})
	_ = cliA.Abort(ctx, s.ID)
}

// When dialing a live remote writer for SSE fails (connection refused),
// following falls back to local replay with source="" so watchRemoteStream
// detects the remote writer and emits a moved reconnect frame.
func TestRefusedSSEFallsBackAndSignalsMoved(t *testing.T) {
	t.Parallel()
	shared := newSplitStore()
	podB := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("ok")), func(string) bool { return true })
	ctx := t.Context()
	s, err := podB.client.NewSession(ctx, contract.NewSession{Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	heldByPeer(t, shared, s.ID, "remote-refused", closedLoopbackURL(t))

	reqCtx, cancel := context.WithTimeout(ctx, testkit.HangLimit)
	defer cancel()
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, podB.server.URL+path(contract.RuntimeRouteStream, s.ID), http.NoBody)
	resp, err := podB.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read fallback stream: %v", err)
	}
	if !strings.Contains(string(body), `event: reconnect`) || !strings.Contains(string(body), contract.WhyMoved) {
		t.Fatalf("fallback stream did not emit moved reconnect:\n%s", string(body))
	}
}
