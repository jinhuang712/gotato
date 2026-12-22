package harness

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// Config.ModelTools may call the Harness and name another profile: no lock is
// held while it runs.
func TestProfileModelToolsMayCallTheHarness(t *testing.T) {
	t.Parallel()
	var h atomic.Pointer[Harness]
	var calls atomic.Int32
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(cfg *testConfig) {
		cfg.ModelTools = func(models.ModelFacts) []models.Tool {
			held := h.Swap(nil)
			if held == nil {
				return nil
			}
			calls.Add(1)
			done := make(chan error, 1)
			go func() {
				held.isDraining()
				_, err := held.ensureProfile("inner", "")
				done <- err
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("ensureProfile inside ModelTools: %v", err)
				}
			case <-time.After(waitFor):
				t.Error("ModelTools runs with a lock of the Harness held")
			}
			return nil
		}
	})
	h.Store(r.h)
	if _, err := r.h.ensureProfile("outer", ""); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("ModelTools checked %d times, want 1", calls.Load())
	}
	for _, name := range []string{"outer@", "inner@"} {
		if _, ok := r.h.registered.lookup(name); !ok {
			t.Errorf("%s is not in the book", name)
		}
	}
}

// Two requests that name a new profile at once register one: the registry and
// the book hold the same model, whichever came first.
func TestProfileRegisteredTwiceAtOnceKeepsOneModel(t *testing.T) {
	t.Parallel()
	const callers = 2
	var armed atomic.Bool
	var inside sync.WaitGroup
	inside.Add(callers)
	r := newRig(t, nil, func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) {
			return testkit.NewFakeModel(testkit.Text("ok")), nil
		}
		cfg.ModelTools = func(models.ModelFacts) []models.Tool {
			if armed.Load() {
				// Neither goes on before both found the profile missing.
				inside.Done()
				inside.Wait()
			}
			return nil
		}
	})
	armed.Store(true)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			if name, err := r.h.ensureProfile("new", ""); err != nil || name != "new@" {
				t.Errorf("ensureProfile = %q, %v", name, err)
			}
		})
	}
	wg.Wait()
	armed.Store(false)
	booked, ok := r.h.registered.lookup("new@")
	if !ok {
		t.Fatal("the profile is not in the book")
	}
	installed, err := r.h.profiles.AgentProfile(t.Context(), "new@")
	if err != nil {
		t.Fatal(err)
	}
	if installed.Model != booked.model {
		t.Error("the registry and the book hold different models")
	}
}

// The book installs a profile again only when it states something else, and
// then keeps the models it has.
func TestProfileBookInstallsWhatChanged(t *testing.T) {
	t.Parallel()
	book := newProfileBook()
	var installed []registeredProfile
	install := func(reg registeredProfile) error {
		installed = append(installed, reg)
		return nil
	}
	register := func(next registeredProfile, installs int) registeredProfile {
		t.Helper()
		if err := book.register("m@high", next, install); err != nil {
			t.Fatal(err)
		}
		if len(installed) != installs {
			t.Fatalf("installed %d times, want %d", len(installed), installs)
		}
		reg, ok := book.lookup("m@high")
		if !ok || reg != installed[installs-1] {
			t.Fatalf("the book holds %+v, %v, want what was installed last", reg, ok)
		}
		return reg
	}
	model, merge := testkit.NewFakeModel(), testkit.NewFakeModel()
	first := registeredProfile{model: model, mergeModel: merge, mergeEffort: "low"}
	register(first, 1)
	same := first
	same.model, same.mergeModel = testkit.NewFakeModel(), testkit.NewFakeModel()
	register(same, 1)

	ceiling := same
	ceiling.softCeiling = 7
	if reg := register(ceiling, 2); reg.softCeiling != 7 || reg.model != model || reg.mergeModel != merge {
		t.Errorf("another soft ceiling = %+v, want it on the models of the first", reg)
	}
	effort := ceiling
	effort.mergeEffort = "minimal"
	if reg := register(effort, 3); reg.model != model || reg.mergeModel != effort.mergeModel {
		t.Errorf("another merge effort = %+v, want the merge model built for it", reg)
	}

	images := effort
	images.facts.Images = true
	refused := errors.New("refused")
	if err := book.register("m@high", images, func(registeredProfile) error { return refused }); !errors.Is(err, refused) {
		t.Fatalf("register = %v, want the error of install", err)
	}
	if reg, _ := book.lookup("m@high"); reg.facts.Images {
		t.Error("the book holds a profile that was not installed")
	}
}
