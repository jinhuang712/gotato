package harness

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// splitRecords exposes only store.Records and store.Lister, never store.Liveness.
type splitRecords struct {
	records store.Records
	lister  store.Lister
}

func (s splitRecords) Create(ctx context.Context, id string, entries []record.Entry, h record.Header) error {
	return s.records.Create(ctx, id, entries, h)
}

func (s splitRecords) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	return s.records.Append(ctx, id, after, entries, h)
}

func (s splitRecords) Load(ctx context.Context, id string) (record.Loaded, error) {
	return s.records.Load(ctx, id)
}

func (s splitRecords) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	return s.records.Log(ctx, id, after, limit)
}

func (s splitRecords) Delete(ctx context.Context, id string) error {
	return s.records.Delete(ctx, id)
}

func (s splitRecords) List(ctx context.Context, q store.ListQuery) (store.ListPage, error) {
	return s.lister.List(ctx, q)
}

// splitLiveness exposes only store.Liveness, never store.Records.
type splitLiveness struct {
	liveness store.Liveness
}

func (s splitLiveness) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	return s.liveness.Beat(ctx, row, ttl)
}

func (s splitLiveness) Instance(ctx context.Context, id string) (store.InstanceState, error) {
	return s.liveness.Instance(ctx, id)
}

// Harness accepts injected Records and Liveness as separate adapters without
// DataDir, persists across instances, settles interrupted Runs, and advertises
// its Address in Liveness.
func TestInjectedSplitStoreAndHostOptions(t *testing.T) {
	mem := store.NewMemoryStore()
	shared := store.Store{
		Records:  splitRecords{records: mem, lister: mem},
		Liveness: splitLiveness{liveness: mem},
	}

	// Seed an interrupted Run from a stopped instance directly in the shared store.
	rec := record.New(record.WithID("crashed"), record.WithMetadata(map[string]string{contract.SessionWorkspace: t.TempDir()}))
	writer, err := store.CreateWriter(t.Context(), shared.Records, rec, "stopped-pod")
	if err != nil {
		t.Fatal(err)
	}
	head := core.NewHeader("crashed", "run-1", 1)
	rec.Emit(core.RunStarted{Header: head})
	rec.Emit(core.MessageCommitted{Header: head, Message: models.UserMessage("hi"), Source: "prompt"})
	if err := writer.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}

	model := testkit.NewFakeModel(testkit.Text("from-pod-1"), testkit.Text("from-pod-2"))
	first := newRig(t, model, func(cfg *testConfig) {
		cfg.DataDir = ""
		cfg.Store = shared
		cfg.Address = "http://10.0.0.1:8080"
		cfg.Bounds = host.Bounds{MaxWarmSessions: 32}
	})

	// Reading context settles the interrupted Run using split Liveness.
	if code := first.do(http.MethodGet, path(contract.RuntimeRouteContext, "crashed"), nil, nil); code != http.StatusOK {
		t.Fatalf("context = %d, want 200", code)
	}
	if n := first.runsEnded("crashed", core.RunStatusFailed); n != 1 {
		t.Fatalf("settled runs = %d, want 1", n)
	}

	s := first.create(t.TempDir())
	first.completes(s.ID, contract.Prompt{Text: "hello"}, 1)

	state, err := shared.Liveness.Instance(t.Context(), first.h.Runner().Instance())
	if err != nil {
		t.Fatal(err)
	}
	if !state.Alive || state.Address != "http://10.0.0.1:8080" {
		t.Fatalf("liveness = %+v, want alive with address http://10.0.0.1:8080", state)
	}

	second := newRig(t, model, func(cfg *testConfig) {
		cfg.DataDir = ""
		cfg.Store = shared
		cfg.Address = "http://10.0.0.2:8080"
	})
	if got := second.session(s.ID); got.ID != s.ID || got.Messages == 0 {
		t.Fatalf("second instance session = %+v, want persisted messages", got)
	}
	second.completes(s.ID, contract.Prompt{Text: "again"}, 2)
}

// New rejects an injected Store that provides Records without Liveness.
func TestInjectedStoreRequiresLiveness(t *testing.T) {
	mem := store.NewMemoryStore()
	_, err := New(Config{
		Store:    store.Store{Records: splitRecords{records: mem, lister: mem}},
		NewModel: func(string, string) (models.Model, error) { return testkit.NewFakeModel(), nil },
	})
	if err == nil {
		t.Fatal("New accepted Store without Liveness")
	}
}

// RuntimeRouteReady returns 200 when ready and 503 while draining.
func TestReadyzReflectsDrainState(t *testing.T) {
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	var before struct {
		OK       bool `json:"ok"`
		Draining bool `json:"draining"`
	}
	if code := r.do(http.MethodGet, contract.RuntimeRouteReady, nil, &before); code != http.StatusOK || !before.OK || before.Draining {
		t.Fatalf("readyz before drain = %d %+v, want 200 ok=true draining=false", code, before)
	}
	if err := r.h.Drain(context.Background()); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	var after struct {
		OK       bool `json:"ok"`
		Draining bool `json:"draining"`
	}
	if code := r.do(http.MethodGet, contract.RuntimeRouteReady, nil, &after); code != http.StatusServiceUnavailable || after.OK || !after.Draining {
		t.Fatalf("readyz after drain = %d %+v, want 503 ok=false draining=true", code, after)
	}
}
