package harness

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

type tenantCtxKey struct{}

type funcAdmitter func(ctx context.Context, admission host.Admission, load host.Load) (func(), error)

func (f funcAdmitter) Admit(ctx context.Context, admission host.Admission, load host.Load) (func(), error) {
	return f(ctx, admission, load)
}

// Config.Admitter receives the incoming HTTP request context and runs before
// goBack so a refused rewind prompt leaves the Session's Record untouched.
func TestAdmitterContextAndRefusalDoesNotRewind(t *testing.T) {
	t.Parallel()
	var reject atomic.Bool
	var seenTenant atomic.Value
	admitter := funcAdmitter(func(ctx context.Context, _ host.Admission, _ host.Load) (func(), error) {
		if v, ok := ctx.Value(tenantCtxKey{}).(string); ok {
			seenTenant.Store(v)
		}
		if reject.Load() {
			return nil, host.ErrCapacity
		}
		return nil, nil
	})
	h, err := New(Config{
		NewModel: func(string, string) (models.Model, error) {
			return testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two")), nil
		},
		Admitter: admitter,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })

	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), tenantCtxKey{}, "tenant-42")
		h.Handler().ServeHTTP(w, r.WithContext(ctx))
	})
	r := &rig{t: t, h: h, server: httptest.NewServer(wrapped)}
	t.Cleanup(r.server.Close)

	s := r.create("ws")
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	if got, _ := seenTenant.Load().(string); got != "tenant-42" {
		t.Fatalf("admitter saw tenant %q, want tenant-42", got)
	}

	reject.Store(true)
	beforeID := r.messageID(s.ID, "second")
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "rewound", Before: beforeID}); status != http.StatusTooManyRequests || code != string(models.CodeLimitExceeded) {
		t.Fatalf("refused rewind = %d %s, want 429 limit_exceeded", status, code)
	}
	for _, ev := range r.storedOf(s.ID) {
		if _, rewound := ev.(core.SessionRewound); rewound {
			t.Fatal("refused prompt mutated Record with SessionRewound")
		}
	}
	if r.messageID(s.ID, "second") != beforeID {
		t.Fatal("second message disappeared after refused rewind")
	}
}

// Config.Admitter can safely read Harness state without AB-BA lock inversion
// against draining checks, and a panic inside Admitter refuses cleanly without
// leaking active counts.
func TestAdmitterInspectsHarnessAndRecoversPanic(t *testing.T) {
	t.Parallel()
	var h *Harness
	var panicNext atomic.Bool
	var sawWorkspace atomic.Value
	admitter := funcAdmitter(func(_ context.Context, admission host.Admission, _ host.Load) (func(), error) {
		ws, err := h.Workspace(models.SessionID(admission.SessionID))
		if err == nil {
			sawWorkspace.Store(ws)
		}
		if panicNext.Load() {
			panic("boom")
		}
		return nil, nil
	})
	var err error
	h, err = New(Config{
		NewModel: func(string, string) (models.Model, error) { return testkit.NewFakeModel(testkit.Text("ok")), nil },
		Admitter: admitter,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })

	r := &rig{t: t, h: h, server: httptest.NewServer(h.Handler())}
	t.Cleanup(r.server.Close)
	s := r.create("lark:room-9")

	// Concurrently poll isDraining while prompts call h.Workspace inside Admitter.
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				_ = h.isDraining()
			}
		}
	})
	r.completes(s.ID, contract.Prompt{Text: "hello"}, 1)
	close(stop)
	wg.Wait()

	if got, _ := sawWorkspace.Load().(string); got != "lark:room-9" {
		t.Fatalf("admitter saw workspace %q, want lark:room-9", got)
	}

	panicNext.Store(true)
	status, code := r.prompt(s.ID, contract.Prompt{Text: "trip"})
	if status != http.StatusTooManyRequests || code != string(models.CodeLimitExceeded) {
		t.Fatalf("panicking admitter = %d %s, want 429 limit_exceeded", status, code)
	}
	if h.admit.runs != 0 || len(h.admit.sessions) != 0 {
		t.Fatalf("admit counts leaked after panic: runs=%d sessions=%v", h.admit.runs, h.admit.sessions)
	}

	// Untyped errors become non-retryable NotRun limit_exceeded refusals.
	wrapped := wrapAdmitRefusal(errors.New("quota exhausted"))
	var rt *models.RuntimeError
	if !errors.As(wrapped, &rt) || !rt.NotRun || rt.Retryable || !strings.Contains(rt.Message, "quota") {
		t.Fatalf("wrapAdmitRefusal = %#v, want non-retryable NotRun error", wrapped)
	}
}
