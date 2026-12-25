package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

// newSplitStore is a Store in memory whose Records and Liveness are apart, as
// those of a shared store are.
func newSplitStore() store.Store {
	mem := store.NewMemoryStore()
	return store.Store{Records: splitRecords{records: mem, lister: mem}, Liveness: splitLiveness{liveness: mem}}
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
	t.Parallel()
	shared := newSplitStore()

	// Seed an interrupted Run from a stopped instance directly in the shared store.
	rec := record.New(record.WithID("crashed"), record.WithMetadata(map[string]string{contract.SessionWorkspace: t.TempDir()}))
	writer, err := store.CreateWriter(t.Context(), shared.Records, rec, "stopped-pod")
	if err != nil {
		t.Fatal(err)
	}
	head := core.NewHeader("crashed", "run-1", 1)
	rec.Emit(t.Context(), core.RunStarted{Header: head})
	rec.Emit(t.Context(), core.MessageCommitted{Header: head, Message: models.UserMessage("hi"), Source: "prompt"})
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
	t.Parallel()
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
	t.Parallel()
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

// A Harness configured with Config.NewModel and nil Config.Models works end to
// end for catalog, default prompts, and explicit model/effort selections.
func TestFactoryOnlyNewModelWithoutModels(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var seen []string
	h, err := New(Config{
		NewModel: func(model, effort string) (models.Model, error) {
			mu.Lock()
			seen = append(seen, model+"@"+effort)
			mu.Unlock()
			return testkit.NewFakeModel(testkit.Text("ok")), nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })
	srv := httptest.NewServer(h.Handler())
	t.Cleanup(srv.Close)

	resp, err := srv.Client().Get(srv.URL + contract.RouteCatalog)
	if err != nil {
		t.Fatal(err)
	}
	var cat contract.Catalog
	_ = json.NewDecoder(resp.Body).Decode(&cat)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !cat.KeySet {
		t.Fatalf("catalog = %d key_set=%v, want 200 true", resp.StatusCode, cat.KeySet)
	}

	createResp, err := srv.Client().Post(srv.URL+contract.RouteSessions, "application/json", strings.NewReader(`{"workspace":"lark:chat-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	var created contract.SessionInfo
	_ = json.NewDecoder(createResp.Body).Decode(&created)
	_ = createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d", createResp.StatusCode)
	}

	promptURL := srv.URL + path(contract.RoutePrompt, created.ID)
	p1, err := srv.Client().Post(promptURL, "application/json", strings.NewReader(`{"text":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = p1.Body.Close()
	if p1.StatusCode != http.StatusAccepted {
		t.Fatalf("default prompt = %d, want 202", p1.StatusCode)
	}
	testkit.Eventually(t, "default run done", func() bool { return !h.isAdmitted(created.ID) })

	p2, err := srv.Client().Post(promptURL, "application/json", strings.NewReader(`{"text":"again","model":"custom/m","effort":"high"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = p2.Body.Close()
	if p2.StatusCode != http.StatusAccepted {
		t.Fatalf("explicit model prompt = %d, want 202", p2.StatusCode)
	}
	testkit.Eventually(t, "explicit run done", func() bool { return !h.isAdmitted(created.ID) })

	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 2 || seen[len(seen)-1] != "custom/m@high" {
		t.Fatalf("NewModel calls = %q, want trailing custom/m@high", seen)
	}
}

// Config.Admitter validates at New and gates concurrent Run admissions.
func TestCustomAdmitterRejectsRuns(t *testing.T) {
	t.Parallel()
	_, err := New(Config{
		NewModel: func(string, string) (models.Model, error) { return testkit.NewFakeModel(), nil },
		Admitter: host.Limits{MaxActiveRuns: -1},
	})
	if err == nil {
		t.Fatal("New accepted invalid Admitter Limits")
	}

	model, release := blocked(testkit.Text("ok"))
	defer release()
	h, err := New(Config{
		NewModel: func(string, string) (models.Model, error) { return model, nil },
		Admitter: host.Limits{MaxActiveRuns: 1},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })

	r := &rig{t: t, h: h, server: httptest.NewServer(h.Handler())}
	t.Cleanup(r.server.Close)
	s1 := r.create("ws")
	s2 := r.create("ws")
	if status, code := r.prompt(s1.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("s1 prompt = %d %s", status, code)
	}
	if status, code := r.prompt(s2.ID, contract.Prompt{Text: "second"}); status != http.StatusTooManyRequests || code != string(models.CodeLimitExceeded) {
		t.Fatalf("s2 prompt over limit = %d %s, want 429 limit_exceeded", status, code)
	}
	release()
	testkit.Eventually(t, "s1 done", func() bool { return r.h.Leases().Runs == 0 })
	if status, code := r.prompt(s2.ID, contract.Prompt{Text: "second"}); status != http.StatusAccepted {
		t.Fatalf("s2 prompt after release = %d %s, want 202", status, code)
	}
}

// Model IDs containing "@" split cleanly on the last separator, and efforts
// containing "@" are rejected so profile names remain unambiguous.
func TestParseProfileWithAtInModelID(t *testing.T) {
	t.Parallel()
	model, effort := contract.ParseProfile(contract.ProfileName("vertex/claude@20250514", "high"))
	if model != "vertex/claude@20250514" || effort != "high" {
		t.Fatalf("ParseProfile = (%q, %q), want (vertex/claude@20250514, high)", model, effort)
	}
	model, effort = contract.ParseProfile(contract.ProfileName("vertex/claude@20250514", ""))
	if model != "vertex/claude@20250514" || effort != "" {
		t.Fatalf("ParseProfile empty effort = (%q, %q)", model, effort)
	}
	if contract.SessionAgent != host.ReservedPrefix+"agent" {
		t.Errorf("the contract reads the profile under %q, which is not the Runner's key", contract.SessionAgent)
	}
	if _, chosen, _ := (factoryModels{}).Choose("vertex/claude@20250514", "bad@effort"); chosen != "" {
		t.Fatal("factoryModels.Choose accepted effort containing @")
	}
}

// GET /daemon/v1/sessions/{id} reports Running=true when another Instance is
// executing Run 2+ of a Session that already has a completed Run 1.
func TestGetSessionReportsRunningOnSecondRemoteRun(t *testing.T) {
	t.Parallel()
	shared := newSplitStore()
	modelA, release2 := blocked(testkit.Text("run-2"))
	defer release2()
	podA := newRig(t, testkit.NewFakeModel(testkit.Text("run-1")), func(cfg *testConfig) {
		cfg.DataDir, cfg.Store, cfg.Address = "", shared, "http://10.0.0.1:8080"
	})
	podB := newRig(t, testkit.NewFakeModel(testkit.Text("unused")), func(cfg *testConfig) {
		cfg.DataDir, cfg.Store, cfg.Address = "", shared, "http://10.0.0.2:8080"
	})
	s := podA.create("ws")
	podA.completes(s.ID, contract.Prompt{Text: "first"}, 1)

	podC := newRig(t, modelA, func(cfg *testConfig) {
		cfg.DataDir, cfg.Store, cfg.Address = "", shared, "http://10.0.0.3:8080"
	})
	if status, code := podC.prompt(s.ID, contract.Prompt{Text: "second"}); status != http.StatusAccepted {
		t.Fatalf("run 2 prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "podB GET session reports Running=true", func() bool {
		var got contract.SessionInfo
		return podB.do(http.MethodGet, path(contract.RouteSession, s.ID), nil, &got) == http.StatusOK && got.Running
	})
}

// A fresh factory-only Instance restores an effort-only stored profile (empty
// model, non-empty effort) before serving /context or /compact.
func TestEffortOnlyFactoryProfileRestoredOnFreshInstance(t *testing.T) {
	t.Parallel()
	shared := newSplitStore()
	newPod := func() *httptest.Server {
		h, err := New(Config{
			Store:    shared,
			NewModel: func(string, string) (models.Model, error) { return testkit.NewFakeModel(testkit.Text("ok")), nil },
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		t.Cleanup(func() { _ = h.Close(context.Background()) })
		srv := httptest.NewServer(h.Handler())
		t.Cleanup(srv.Close)
		return srv
	}
	srv1 := newPod()
	resp, err := srv1.Client().Post(srv1.URL+contract.RouteSessions, "application/json", strings.NewReader(`{"workspace":"ws","effort":"high"}`))
	if err != nil {
		t.Fatal(err)
	}
	var created contract.SessionInfo
	_ = json.NewDecoder(resp.Body).Decode(&created)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || created.Effort != "high" {
		t.Fatalf("create = %d %+v", resp.StatusCode, created)
	}

	srv2 := newPod()
	ctxResp, err := srv2.Client().Get(srv2.URL + path(contract.RuntimeRouteContext, created.ID))
	if err != nil {
		t.Fatal(err)
	}
	_ = ctxResp.Body.Close()
	if ctxResp.StatusCode != http.StatusOK {
		t.Fatalf("fresh instance GET /context for effort-only profile = %d, want 200", ctxResp.StatusCode)
	}
}

type recordingAdmitter struct {
	mu    sync.Mutex
	loads []host.Load
}

func (a *recordingAdmitter) Admit(_ context.Context, _ host.Admission, load host.Load) (func(), error) {
	a.mu.Lock()
	a.loads = append(a.loads, load)
	a.mu.Unlock()
	return func() {}, nil
}

// Config.Admitter receives live Runner ActiveSessions and WarmSessions counts.
func TestAdmitterReceivesActiveAndWarmSessionLoad(t *testing.T) {
	t.Parallel()
	rec := &recordingAdmitter{}
	h, err := New(Config{
		NewModel: func(string, string) (models.Model, error) { return testkit.NewFakeModel(testkit.Text("ok")), nil },
		Admitter: rec,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })
	r := &rig{t: t, h: h, server: httptest.NewServer(h.Handler())}
	t.Cleanup(r.server.Close)

	s1 := r.create("ws")
	r.completes(s1.ID, contract.Prompt{Text: "warm up"}, 1)
	testkit.Eventually(t, "s1 idle and warm", func() bool { return !h.isAdmitted(s1.ID) && h.Runner().WarmSessions() >= 1 })

	s2 := r.create("ws")
	r.completes(s2.ID, contract.Prompt{Text: "check load"}, 1)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.loads) < 2 || rec.loads[len(rec.loads)-1].WarmSessions < 1 {
		t.Fatalf("recorded admitter loads = %+v, want WarmSessions >= 1 on second Run", rec.loads)
	}
}
