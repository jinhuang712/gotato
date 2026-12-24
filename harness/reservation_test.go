package harness

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// reservedRig is a Harness that holds its first Run between the reservation and
// the launch, in Config.Pin, until open is given what that answers.
type reservedRig struct {
	*rig

	parent, id string
	pinning    chan struct{}
	pinned     chan error
}

func newReservedRig(t *testing.T, scripts ...testkit.Script) *reservedRig {
	t.Helper()
	r := &reservedRig{pinning: make(chan struct{}), pinned: make(chan error, 1)}
	var first sync.Once
	r.rig = newRig(t, testkit.NewFakeModel(scripts...), func(c *testConfig) {
		c.Pin = func(models.SessionID, string) (release func(), err error) {
			first.Do(func() {
				close(r.pinning)
				err = <-r.pinned
			})
			return nil, err
		}
	})
	r.parent = r.stores(map[string]string{contract.SessionCollabGroup: "group"})
	r.id = r.stores(map[string]string{
		contract.SessionCollabGroup: "group", contract.SessionParent: r.parent, contract.SessionSpawnMode: contract.SpawnModeNotify,
	})
	return r
}

// stores makes a Session with metadata, and returns its ID.
func (r *rig) stores(metadata map[string]string) string {
	r.t.Helper()
	info, err := r.h.runner.CreateSession(r.t.Context(), host.CreateSessionRequest{Metadata: metadata})
	if err != nil {
		r.t.Fatal(err)
	}
	return info.ID
}

// posted is the answer to a request: a refusal, or what became of a message.
type posted struct {
	errorBody
	contract.Sent

	status int
}

// posts sends a request and returns its answer once it is there.
func (r *rig) posts(route, id string, body any) <-chan posted {
	r.t.Helper()
	answers := make(chan posted, 1)
	go func() {
		var got posted
		got.status = r.do(http.MethodPost, path(route, id), body, &got)
		answers <- got
	}()
	return answers
}

// reserves asks for a Run, and returns once that is reserved.
func (r *reservedRig) reserves() <-chan posted {
	r.t.Helper()
	answer := r.posts(contract.RoutePrompt, r.id, contract.Prompt{Text: "work"})
	<-r.pinning
	return answer
}

func (r *rig) wantRefused(what string, got posted, words string) {
	r.t.Helper()
	if got.status != http.StatusConflict || !got.NotRun || !strings.Contains(got.Message, words) {
		r.t.Errorf("%s = %d %+v, want 409, not run, and %q", what, got.status, got.errorBody, words)
	}
}

// A stop that comes while a Run is only reserved is taken, and the Run is refused
// and does nothing. Only a person's stop keeps the Session stopped.
func TestAStopReachesARunThatIsOnlyReserved(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stop  func(*reservedRig) error
		words string
		mark  string
	}{
		"by the person": {func(r *reservedRig) error {
			if status := r.stop(r.id); status != http.StatusAccepted {
				return errors.New(http.StatusText(status))
			}
			return nil
		}, "the user stopped it", metadataTrue},
		"by its agent": {func(r *reservedRig) error {
			_, err := r.h.control(r.t.Context(), r.parent, r.id, contract.ControlTerminate)
			return err
		}, "the agent it works for", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newReservedRig(t, testkit.Text("did all of it"))
			prompt := r.reserves()
			err := c.stop(r)
			r.pinned <- nil
			if err != nil {
				t.Errorf("the stop = %v", err)
			}
			r.wantRefused("the prompt", <-prompt, c.words)
			testkit.Eventually(t, "the reservation to go", func() bool { return !r.h.isAdmitted(r.id) })
			if calls := r.model.Calls(); calls != 0 {
				t.Errorf("the stopped Run called the model %d times", calls)
			}
			testkit.Eventually(t, "the store to say so", func() bool { return r.metadata(r.id)[contract.SessionHumanStopped] == c.mark })
		})
	}
}

// A stop ends what the start of a reserved Run waits for, and the Session is free
// for the next one.
func TestAStopEndsTheWaitOfAReservation(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	id := r.create(t.TempDir()).ID
	letGo, ok := r.h.sessions.tryClaimScope(id)
	if !ok {
		t.Fatal("the scope is taken")
	}
	letGo = sync.OnceFunc(letGo)
	defer letGo()
	prompt := r.posts(contract.RoutePrompt, id, contract.Prompt{Text: "work"})
	testkit.Eventually(t, "the reservation", func() bool { return r.h.isAdmitted(id) })
	if status := r.stop(id); status != http.StatusAccepted {
		t.Errorf("stop = %d", status)
		letGo()
	}
	r.wantRefused("the prompt", <-prompt, "the user stopped it")
	letGo()
	r.completes(id, contract.Prompt{Text: "again"}, 1)
}

// A stop meets the reservation or the Run: once the Run is handed over it is the
// Runner's to stop, and one that was stopped before is not handed over. The start
// is told of either stop, until the Run started.
func TestAReservationIsStoppedOrHandedOver(t *testing.T) {
	t.Parallel()
	b := newSessionBook()
	if b.noteStop("s", errStoppedAtStart) {
		t.Error("a stop found a reservation where there is none")
	}
	for _, c := range []struct {
		what   string
		before func() error
		// alone says that the stop needs no Runner, and told that the start knows it.
		alone, told bool
	}{
		{"reserved", func() error { return nil }, true, true},
		{"handed over", func() error { return b.handOver("s") }, false, true},
		{"started", func() error { b.runStarted("s", "r1"); return nil }, false, false},
	} {
		mustReserve(t, &b)
		ctx, done := b.startUnder(t.Context(), "s")
		if err := c.before(); err != nil {
			t.Fatal(err)
		}
		if alone := b.noteStop("s", errStoppedAtStart); alone != c.alone || b.noteStop("s", errDeletedAtStart) != alone {
			t.Errorf("%s: the stop was enough = %t, want %t both times", c.what, alone, c.alone)
		}
		if told := errors.Is(context.Cause(ctx), errStoppedAtStart); told != c.told {
			t.Errorf("%s: the start was told %v, want the first stop: %t", c.what, context.Cause(ctx), c.told)
		}
		if err := b.handOver("s"); errors.Is(err, errStoppedAtStart) != c.told {
			t.Errorf("%s: handed over after the stop = %v", c.what, err)
		}
		done()
		b.endAdmission("s")
		b.done()
	}
}
