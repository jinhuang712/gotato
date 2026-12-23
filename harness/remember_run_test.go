package harness

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/experimental"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

const (
	rememberDefined = `"name":"` + contract.ToolRemember + `"`
	rememberGone    = "no longer: " + contract.ToolRemember
)

// rememberState is the remember feature as a Client sets it.
type rememberState bool

const (
	rememberOff rememberState = false
	rememberOn  rememberState = true
)

// rememberRig is a rig with the remember feature, whose model waits in its
// first call until open is called.
type rememberRig struct {
	*rig

	model *testkit.FuncModel
	queue *proposals.Store
	id    string
	open  func()
}

// newRememberRig starts a Run with the feature as state says, and returns once
// its first model call waits. replies answer the calls in order.
func newRememberRig(t *testing.T, state rememberState, replies ...func() (testkit.Script, error)) *rememberRig {
	t.Helper()
	gate, called := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	model := testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		n := int(calls.Add(1)) - 1
		if n == 0 {
			close(called)
			select {
			case <-gate:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if n >= len(replies) {
			return testkit.Text("extra"), nil
		}
		return replies[n]()
	})
	global := t.TempDir()
	r := &rememberRig{model: model, queue: proposals.New(t.TempDir(), global, rules.NewStore()), open: sync.OnceFunc(func() { close(gate) })}
	r.rig = newRig(t, nil, func(cfg *testConfig) {
		withModel(model)(cfg)
		cfg.Proposals, cfg.Experimental = r.queue, experimental.New(global)
	})
	t.Cleanup(r.open)
	r.turn(state)
	r.id = r.create(t.TempDir()).ID
	if status, code := r.prompt(r.id, contract.Prompt{Text: "p1"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	select {
	case <-called:
	case <-time.After(waitFor):
		t.Fatal("timed out waiting for the first model call")
	}
	return r
}

// turn turns the feature to state, as a Client does.
func (r *rememberRig) turn(state rememberState) {
	r.t.Helper()
	on := bool(state)
	var got contract.ExperimentalState
	if code := r.do(http.MethodPost, contract.RouteExperimental, contract.SetExperimental{Remember: &on}, &got); code != http.StatusOK || got.Flags.Remember != on {
		r.t.Fatalf("turn remember to %t = %d %+v", on, code, got)
	}
}

// settled waits until the Session has no Run in flight and the model was called
// calls times, and returns the requests.
func (r *rememberRig) settled(calls int) []models.ModelRequest {
	r.t.Helper()
	eventually(r.t, "the Runs to settle", func() bool { return !r.h.isAdmitted(r.id) && len(r.model.Requests()) >= calls })
	requests := r.model.Requests()
	if len(requests) != calls {
		r.t.Fatalf("the model was called %d times, want %d", len(requests), calls)
	}
	return requests
}

// proposed fails unless the queue holds exactly the rules of slugs, oldest first.
func (r *rememberRig) proposed(slugs ...string) {
	r.t.Helper()
	list, err := r.queue.List("")
	if err != nil {
		r.t.Fatal(err)
	}
	var got []string
	for _, p := range slices.Backward(list.Proposals) {
		got = append(got, p.Slug)
	}
	if !slices.Equal(got, slugs) {
		r.t.Fatalf("the proposed rules are %q, want %q", got, slugs)
	}
}

// proposes is a reply that calls remember for the rule slug, after pick looked
// the tool up. The calls are named after slug.
func proposes(t *testing.T, slug string) func() (testkit.Script, error) {
	t.Helper()
	return func() (testkit.Script, error) {
		return testkit.ToolCalls(
			mcpCall(t, models.ToolCallID("pick-"+slug), models.PickToolName, map[string]string{"query": contract.ToolRemember}),
			through(t, models.ToolCallID("call-"+slug), contract.ToolRemember, contract.RememberArgs{
				Action: contract.ProposalActionCreate, ID: slug, Scope: contract.RuleScopeGlobal, Body: "Rule " + slug + ".",
			}),
		), nil
	}
}

// rememberOutcome is what became of the calls of proposes in the request that
// holds their results: whether pick found remember, and whether it ran.
func rememberOutcome(request models.ModelRequest, slug string) (found, ran bool) {
	found = strings.Contains(toolResultText(request, models.ToolCallID("pick-"+slug)), rememberDefined)
	ran = strings.HasPrefix(toolResultText(request, models.ToolCallID("call-"+slug)), "Queued rule proposal")
	return found, ran
}

// assertRememberRan checks that the calls of proposes found remember and ran it.
func assertRememberRan(t *testing.T, request models.ModelRequest, slug string) {
	t.Helper()
	if found, ran := rememberOutcome(request, slug); !found || !ran {
		t.Errorf("%s: pick found remember = %t and it ran = %t, want both true (%s)", slug, found, ran, toolResultError(request, models.ToolCallID("call-"+slug)))
	}
}

// assertRememberBlocked checks that the calls of proposes neither found remember
// nor ran it.
func assertRememberBlocked(t *testing.T, request models.ModelRequest, slug string) {
	t.Helper()
	if found, ran := rememberOutcome(request, slug); found || ran {
		t.Errorf("%s: pick found remember = %t and it ran = %t, want both false (%s)", slug, found, ran, toolResultError(request, models.ToolCallID("call-"+slug)))
	}
}

// offersRemember checks how often a request tells that remember came and went.
func offersRemember(t *testing.T, what string, request models.ModelRequest, came, gone int) {
	t.Helper()
	if gotCame, gotGone := offerNotices(request, rememberDefined), offerNotices(request, rememberGone); gotCame != came || gotGone != gone {
		t.Errorf("%s tells %d times of remember and %d times that it went, want %d and %d", what, gotCame, gotGone, came, gone)
	}
}

// remember turned off in the middle of a Run stays with that Run, whose next
// Turn can find and run it; the next Run is told that it went and has none.
func TestRememberTurnedOffCountsAtTheNextRun(t *testing.T) {
	t.Parallel()
	pick := func() (testkit.Script, error) {
		return testkit.ToolCalls(mcpCall(t, "look", models.PickToolName, map[string]string{"query": contract.ToolRemember})), nil
	}
	r := newRememberRig(t, rememberOn, pick, proposes(t, "kept"), answer("one"), proposes(t, "late"), answer("two"))
	r.turn(rememberOff)
	r.open()
	requests := r.settled(3)
	offersRemember(t, "the second Turn", requests[1], 1, 0)
	assertRememberRan(t, requests[2], "kept")
	r.proposed("kept")

	r.completes(r.id, contract.Prompt{Text: "p2"}, 2)
	requests = r.settled(5)
	offersRemember(t, "the next Run", requests[3], 1, 1)
	assertRememberBlocked(t, requests[4], "late")
	r.proposed("kept")
	checkGrows(t, "the next Run", requests[2], requests[3])
}

// remember turned on in the middle of a Run is not there for that Run, which a
// /remember cannot be sent to; the next Run is told of it and can run it.
func TestRememberTurnedOnCountsAtTheNextRun(t *testing.T) {
	t.Parallel()
	r := newRememberRig(t, rememberOff, proposes(t, "early"), proposes(t, "early-too"), answer("one"), proposes(t, "now"), answer("two"))
	r.turn(rememberOn)
	for _, kind := range []string{contract.MessageSteer, contract.MessageFollowUp, contract.MessageInterrupt} {
		var refusal errorBody
		message := contract.Message{Kind: kind, Text: "/remember this"}
		if code := r.do(http.MethodPost, path(contract.RouteMessages, r.id), message, &refusal); code != http.StatusBadRequest || refusal.Message != errRememberNextRun.Error() {
			t.Errorf("/remember as a %s = %d %q, want 400 until the next Run", kind, code, refusal.Message)
		}
	}
	r.open()
	requests := r.settled(3)
	for i, request := range requests {
		offersRemember(t, "a request of the first Run", request, 0, 0)
		if strings.Contains(testkit.UserText(request), "/remember") {
			t.Errorf("request %d holds the /remember that was refused", i+1)
		}
	}
	assertRememberBlocked(t, requests[1], "early")
	assertRememberBlocked(t, requests[2], "early-too")
	r.proposed()

	r.completes(r.id, contract.Prompt{Text: "/remember this"}, 2)
	requests = r.settled(5)
	offersRemember(t, "the next Run", requests[3], 1, 0)
	assertRememberRan(t, requests[4], "now")
	r.proposed("now")
}

// A Run that follows on from a failed one is a Run of its own: it has remember
// as the feature is when it starts, in its first Turn.
func TestRememberCountsAtAFollowOnRun(t *testing.T) {
	t.Parallel()
	for name, state := range map[string]rememberState{"turned on": rememberOn, "turned off": rememberOff} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRememberRig(t, !state, refuse(), proposes(t, "followed"), answer("done"))
			if status, sent := r.send(r.id, contract.MessageFollowUp, "f1"); status != http.StatusAccepted || !sent.Queued {
				t.Fatalf("follow-up = %d %+v", status, sent)
			}
			r.turn(state)
			r.open()
			requests := r.settled(3)
			if !strings.Contains(testkit.UserText(requests[1]), "f1") {
				t.Fatalf("the second request does not follow with the queued message: %q", testkit.UserText(requests[1]))
			}
			if state == rememberOn {
				offersRemember(t, "the follow-on Run", requests[1], 1, 0)
				r.proposed("followed")
				assertRememberRan(t, requests[2], "followed")
			} else {
				offersRemember(t, "the follow-on Run", requests[1], 1, 1)
				r.proposed()
				assertRememberBlocked(t, requests[2], "followed")
			}
		})
	}
}

// A /remember sent while a Run that ended is still released does not go to that
// Run, so it is not refused for it: it waits, and starts the next.
func TestRememberSentAsARunEndsStartsTheNext(t *testing.T) {
	t.Parallel()
	flags, on := experimental.New(""), true
	r, id, release := endingRig(t, func(cfg *testConfig) {
		cfg.Proposals, cfg.Experimental = proposals.New("", t.TempDir(), rules.NewStore()), flags
	})
	if _, err := flags.Set(contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(20*time.Millisecond, release)
	if status, sent := r.send(id, contract.MessageFollowUp, "/remember this"); status != http.StatusAccepted || sent.Queued {
		t.Fatalf("/remember as a Run ends = %d %+v, want 202 and a Run of its own", status, sent)
	}
	eventually(t, "the next Run", func() bool { return r.runsEnded(id, core.RunStatusCompleted) == 2 })
	last, _ := r.model.LastRequest()
	offersRemember(t, "the next Run", last, 1, 0)
	if !strings.Contains(testkit.UserText(last), "The user invoked /remember") {
		t.Errorf("the next Run was not asked to remember: %q", testkit.UserText(last))
	}
}

// switchedFlags is the feature as reads found it: on for the first reads, and
// then off.
type switchedFlags struct {
	ExperimentalService

	reads atomic.Int32
}

func (s *switchedFlags) EnabledRemember() bool { return s.reads.Add(-1) >= 0 }

// A /remember that was on when it was read and off when its Run was admitted
// is refused, and takes the Session back to no earlier message.
func TestRememberTurnedOffBeforeItsRunIsAdmittedTakesNothingBack(t *testing.T) {
	t.Parallel()
	flags := &switchedFlags{}
	r := newRig(t, testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"), testkit.Text("three")), func(cfg *testConfig) {
		cfg.Proposals, cfg.Experimental = proposals.New(t.TempDir(), t.TempDir(), rules.NewStore()), flags
	})
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	eventually(t, "the Run to be released", func() bool { return !r.h.isAdmitted(s.ID) })
	flags.reads.Store(1)
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "/remember this", Before: r.messageID(s.ID, "second")}); status != http.StatusBadRequest || code != string(models.CodeInvalidArgument) {
		t.Fatalf("/remember = %d %s, want 400", status, code)
	}
	if r.h.isAdmitted(s.ID) || r.h.Leases().Runs != 0 {
		t.Error("the refused /remember left its admission behind")
	}
	r.completes(s.ID, contract.Prompt{Text: "third"}, 3)
	if last, _ := r.model.LastRequest(); !strings.Contains(testkit.UserText(last), "second") {
		t.Errorf("the refused /remember took the Session back: %q", testkit.UserText(last))
	}
}

// The pin belongs to the Run that started first under an admission, even one
// that ended before its first Turn was prepared, and moves with the next. With
// no admission the feature counts as it is.
func TestRememberPinFollowsTheRunsOfAnAdmission(t *testing.T) {
	t.Parallel()
	flags := experimental.New("")
	r := newRig(t, testkit.NewFakeModel(), func(cfg *testConfig) {
		cfg.Proposals, cfg.Experimental = proposals.New("", t.TempDir(), rules.NewStore()), flags
	})
	h := r.h
	turn := func(on bool) func() bool {
		return func() bool {
			if _, err := flags.Set(contract.SetExperimental{Remember: &on}); err != nil {
				t.Error(err)
			}
			return false
		}
	}
	repin := func(run models.RunID) func() bool { return func() bool { return h.repinRemember("s", run) } }
	for _, step := range []struct {
		what             string
		do               func() bool
		changed, offered bool
	}{
		{"it is turned on with no Run", turn(true), false, true},
		{"a Run is reserved", func() bool { _ = h.reserve("s"); return false }, false, true},
		{"it is turned off before the pin", turn(false), false, false},
		{"the Run pins it", func() bool { return h.pinRemember("s") }, false, false},
		{"the Run starts", func() bool { h.runStarted("s", "r1"); return false }, false, false},
		{"it is turned on", turn(true), false, false},
		{"a Turn of no Run", repin(""), false, false},
		{"a Turn of the next Run", repin("r2"), true, true},
		{"it is turned off again", turn(false), false, true},
		{"a later Turn of that Run", repin("r2"), false, true},
		{"it is turned on before the one after", turn(true), false, true},
		{"a Turn of the one after", repin("r3"), false, true},
		{"the admission ends", func() bool { h.unreserve("s"); return false }, false, true},
		{"it is turned off with no Run", turn(false), false, false},
		{"another Run is reserved", func() bool { _ = h.reserve("s"); return false }, false, false},
		{"that Run pins it", func() bool { return h.pinRemember("s") }, false, false},
		{"it is turned on for the next", turn(true), false, false},
		{"its first Turn, before run_started is read", repin("r4"), false, false},
		{"run_started is read", func() bool { h.runStarted("s", "r4"); return false }, false, false},
		{"a Turn of the Run after it", repin("r5"), true, true},
		{"that admission ends", func() bool { h.unreserve("s"); return false }, false, true},
	} {
		if changed, offered := step.do(), h.rememberOffered("s"); changed != step.changed || offered != step.offered {
			t.Fatalf("%s: changed = %t, offered = %t, want %t and %t", step.what, changed, offered, step.changed, step.offered)
		}
	}
}
