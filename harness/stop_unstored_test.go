package harness

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// stopsUnstored has the person stop the Session, and fails the test unless the
// answer says that the store failed and claims neither a success nor that nothing
// was done.
func (r *rig) stopsUnstored(id, when string) {
	r.t.Helper()
	var body errorBody
	status := r.do(http.MethodPost, path(contract.RuntimeRouteAbort, id), nil, &body)
	if status != http.StatusServiceUnavailable || body.Code != string(models.CodeStoreFailure) || body.NotRun || !body.Retryable {
		r.t.Errorf("%s the stop = %d %+v, want 503 store_failure, retryable and not said to be not run", when, status, body)
	}
}

// heardNothingAfterARestart fails the test if the next Daemon on the store wakes
// the parent with the report of its helper.
func heardNothingAfterARestart(t *testing.T, sessions *listedStore) {
	t.Helper()
	next := newOwedRig(t, sessions)
	next.lookedAround()
	next.closes()
	if got := next.reported(leftParent); len(got) != 0 {
		t.Errorf("the next Daemon woke the stopped Session with the reports of %q", got)
	}
}

// A stop that the store does not take ends the work and is no success. The person
// repeats it once the store is back, with no Run left to end, and what is answered
// as stopped then holds for the next Daemon, which has a report for the Session.
func TestAStopTheStoreDidNotTakeIsNoSuccessUntilItIsRepeated(t *testing.T) {
	t.Parallel()
	for name, reserved := range map[string]bool{"of a Run that is only reserved": true, "of a Run at work": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sessions := newListedStore()
			pin, pinning, pinned := holdOnce("")
			model, release := blocked(testkit.Text("ok"))
			r := newRig(t, model, func(c *testConfig) {
				sessions.use(c)
				if reserved {
					c.Registry = pinsWith(func(models.SessionID, string) (func(), error) { return nil, pin("") })
				}
			})
			t.Cleanup(func() { pinned(); release() })
			r.lookedAround()
			sessions.leaves(t, core.RunStatusCompleted)
			prompted := r.posts(contract.RoutePrompt, leftParent, contract.Prompt{Text: "go"})
			if reserved {
				testkit.Receive(t, "the reservation", pinning)
			} else {
				testkit.Eventually(t, "the Run", func() bool { return model.Calls() == 1 })
			}

			sessions.write(downFor(leftParent))
			r.stopsUnstored(leftParent, "while the store is down")
			pinned()
			testkit.Receive(t, "the answer to the prompt", prompted)
			testkit.Eventually(t, "the work to end", func() bool { return !r.h.isAdmitted(leftParent) })
			if reserved && model.Calls() != 0 {
				t.Errorf("the stopped Run called the model %d times", model.Calls())
			}
			r.stopsUnstored(leftParent, "repeated while the store is down")

			sessions.write(func(string) error { return nil })
			if code := r.stop(leftParent); code != http.StatusAccepted {
				t.Errorf("the stop repeated once the store is back = %d, want 202", code)
			}
			r.holdsStopped(leftParent, "as the repeated stop is answered")
			if code := r.stop(leftParent); code != http.StatusConflict {
				t.Errorf("a stop with no Run and nothing left to store = %d, want 409", code)
			}
			heardNothingAfterARestart(t, sessions)
		})
	}
}

// What the person wrote after a stop that the store did not take is the last word:
// a late repeat of the stop finds no Run and stores nothing over it.
func TestARepeatedStopLeavesWhatThePersonWroteSince(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	model, release := blocked(testkit.Text("ok"), testkit.Text("ok"))
	r := newRig(t, model, sessions.use)
	t.Cleanup(release)
	id := r.create(t.TempDir()).ID
	r.goesOn(id)
	testkit.Eventually(t, "the Run", func() bool { return model.Calls() == 1 })
	sessions.write(downFor(id))
	r.stopsUnstored(id, "while the store is down")
	testkit.Eventually(t, "the work to end", func() bool { return !r.h.isAdmitted(id) })
	sessions.write(func(string) error { return nil })
	release()
	r.goesOn(id)
	r.rests(id, 1)
	if code := r.stop(id); code != http.StatusConflict {
		t.Errorf("the late stop = %d, want 409", code)
	}
	r.holdsNoStop(id, "after the person wrote")
}

// A Client that goes away while its stop is stored does not leave the Run going.
func TestAStopOutlivesTheClientThatAskedForIt(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	model, release := blocked(testkit.Text("ok"))
	r := newRig(t, model, sessions.use)
	t.Cleanup(release)
	id := r.create(t.TempDir()).ID
	r.goesOn(id)
	testkit.Eventually(t, "the Run", func() bool { return model.Calls() == 1 })
	began, goOn := sessions.holdWrite(id)
	t.Cleanup(goOn)
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	served := make(chan struct{})
	go func() {
		defer close(served)
		request := httptest.NewRequestWithContext(ctx, http.MethodPost, path(contract.RuntimeRouteAbort, id), http.NoBody)
		r.h.Handler().ServeHTTP(httptest.NewRecorder(), request)
	}()
	testkit.Receive(t, "the write of the stop", began)
	leave()
	goOn()
	testkit.Receive(t, "the stop to be served", served)
	testkit.Eventually(t, "the Run to end", func() bool { return r.runsEnded(id, core.RunStatusCanceled) == 1 })
	r.holdsStopped(id, "after the Client left")
}

// A repeated stop keeps a change of writer or a deletion visible to the Client.
// A stop owed to a Session that went away must not follow its ID into a new one.
func TestAStopRetryAfterTheSessionMovesOrGoes(t *testing.T) {
	t.Parallel()
	for _, gone := range []bool{false, true} {
		c := newDeleteCluster(t, false)
		h := c.other.h
		if _, err := h.facts(t.Context(), c.parent); err != nil {
			t.Fatal(err)
		}
		h.sessions.note(c.parent, map[string]string{contract.SessionHumanStopped: metadataTrue})
		if !h.sessions.owesStop(c.parent) {
			t.Fatal("no pending stop")
		}
		if !gone {
			c.claims(t)
		} else if err := c.writer.h.runner.DeleteSession(t.Context(), c.parent); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path(contract.RuntimeRouteAbort, c.parent), nil)
		request.Header.Set(httpapi.ForwardedHeader, "true")
		got := testkit.Receive(t, "the stop retry", c.asks(request))
		if !gone {
			c.notWriter(t, got)
		} else if got.status != http.StatusNotFound || h.sessions.owesStop(c.parent) {
			t.Errorf("after deletion got %d, pending stop %t", got.status, h.sessions.owesStop(c.parent))
		}
	}
}
