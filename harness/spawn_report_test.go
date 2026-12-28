package harness

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// helpers is a conversation whose first Run starts n background helpers. Each
// waits until release is closed, and the parent's Run goes on until its model
// may answer.
type helpers struct {
	*rig

	parent  string
	n       int
	release chan struct{}
	answer  chan struct{}
}

func newHelpers(t *testing.T, n int, change func(*testConfig)) *helpers {
	t.Helper()
	s := &helpers{n: n, release: make(chan struct{}), answer: make(chan struct{})}
	s.rig, _ = newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		switch user := testkit.UserText(req); {
		case strings.Contains(user, "go on"):
			return testkit.Text("ok"), nil
		case strings.Contains(user, "bg-worker"):
			return after(ctx, s.release, "bg-done")
		case strings.Contains(user, "start-bg") && len(testkit.ToolResults(req)) == 0:
			calls := make([]models.ToolCall, n)
			for i := range calls {
				calls[i] = spawnOf(t, fmt.Sprint("c", i), contract.SpawnArgs{Prompt: "bg-worker", Mode: contract.SpawnModeNotify})
			}
			return testkit.ToolCalls(calls...), nil
		case strings.Contains(user, "start-bg"):
			return after(ctx, s.answer, "started")
		}
		return testkit.Text("ok"), nil
	}, change)
	s.parent = s.create(t.TempDir()).ID
	if status, code := s.prompt(s.parent, contract.Prompt{Text: "start-bg"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	s.reaches("helper", n, s.h.slots.inUse)
	testkit.Eventually(t, "the spawn calls are answered", func() bool { return len(s.children()) == n })
	return s
}

// after answers with text once open is closed.
func after(ctx context.Context, open chan struct{}, text string) (testkit.Script, error) {
	select {
	case <-open:
		return testkit.Text(text), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// reaches waits until count is want, as long as each next one comes in time.
func (r *rig) reaches(what string, want int, count func() int) {
	r.t.Helper()
	for nth := range want {
		testkit.Eventually(r.t, fmt.Sprint(what, " ", nth+1), func() bool { return count() > nth })
	}
}

// children are the IDs of the helpers, as the spawn calls answered them.
func (s *helpers) children() []string {
	var ids []string
	for i := range s.n {
		if result, _ := s.findToolResult(s.parent, models.ToolCallID(fmt.Sprint("c", i))); result != nil {
			ids = append(ids, result.Metadata[contract.MetaSessionID])
		}
	}
	return ids
}

// reported are the helpers whose report the parent read, one for each time.
func (r *rig) reported(parent string) []string {
	var ids []string
	for _, event := range r.storedOf(parent) {
		e, ok := event.(core.MessageCommitted)
		if !ok {
			continue
		}
		if from := wording.Read(e.Message).From; from != nil && from.Kind == contract.SenderHelper {
			ids = append(ids, from.ID)
		}
	}
	return ids
}

// heard waits until the parent rests, and expects one report of each helper.
func (s *helpers) heard(r *rig) {
	s.t.Helper()
	want := slices.Sorted(slices.Values(s.children()))
	r.reaches("report", s.n, func() int { return len(r.reported(s.parent)) })
	testkit.Eventually(s.t, "the parent rests", func() bool { return r.h.reports.pending(s.parent) == 0 && !r.h.isRunning(s.parent) })
	if got := slices.Sorted(slices.Values(r.reported(s.parent))); !slices.Equal(got, want) {
		s.t.Errorf("the parent read the reports of %q, want one of each of %q", got, want)
	}
	for _, id := range want {
		testkit.Eventually(s.t, "the helper is marked", func() bool { return r.metadata(id)[contract.SessionNotified] == "true" })
	}
}

// waits reports whether a queue is known to have the helper's report now, or its
// parent read it a moment ago.
func (r *reports) waits(helper string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	one := r.of[helper]
	return one != nil && one.message != "" && !one.unsure
}

// queued ends the helpers while the parent works, and waits until its queue has
// their reports.
func (s *helpers) queued() {
	s.t.Helper()
	close(s.release)
	testkit.Eventually(s.t, "the reports wait", func() bool {
		return !slices.ContainsFunc(s.children(), func(id string) bool { return !s.h.reports.waits(id) })
	})
}

// A Client tells a report from a message of the person: it is neither among those
// that wait for the Run nor among those that a stop dropped, also for a Client that
// comes later.
func TestAReportIsNoMessageOfThePerson(t *testing.T) {
	t.Parallel()
	s := newHelpers(t, 1, nil)
	s.queued()
	client := func() *timeline.State {
		state := timeline.New()
		for _, event := range s.storedOf(s.parent) {
			state.Apply(event)
		}
		return state
	}
	testkit.Eventually(t, "the report is told apart", func() bool { return len(client().Queue()) == 0 })
	if code := s.stop(s.parent); code/100 != 2 {
		t.Fatalf("stop = %d", code)
	}
	testkit.Eventually(t, "the report is dropped", func() bool {
		return slices.ContainsFunc(s.storedOf(s.parent), func(e core.Event) bool { return e.Kind() == core.EventKindMessageDropped })
	})
	if got := client().Dropped(); len(got) != 0 {
		t.Errorf("the person is told that %+v was not sent", got)
	}
}

// The reports of helpers that end at once are each told from the messages of
// the person.
func TestReportsThatComeAtOnceAreNoMessagesOfThePerson(t *testing.T) {
	t.Parallel()
	s := newHelpers(t, 5, nil)
	s.queued()
	testkit.Eventually(t, "every report is told apart", func() bool {
		state := timeline.New()
		for _, event := range s.storedOf(s.parent) {
			state.Apply(event)
		}
		return len(state.Queue()) == 0
	})
}

// A report that waits in the queue as the person stops the parent is not lost:
// the parent rests, and hears it once the person goes on.
func TestAStopKeepsTheReportOfABackgroundHelper(t *testing.T) {
	t.Parallel()
	s := newHelpers(t, 1, nil)
	s.queued()
	if got := s.metadata(s.children()[0])[contract.SessionNotified]; got != "" {
		t.Errorf("a report nobody read is marked %q", got)
	}
	if code := s.stop(s.parent); code/100 != 2 {
		t.Fatalf("stop = %d", code)
	}
	testkit.Eventually(t, "the parent rests", func() bool {
		return s.runsEnded(s.parent, core.RunStatusCanceled) == 1 && s.h.reports.pending(s.parent) == 0
	})
	if got := s.reported(s.parent); len(got) != 0 {
		t.Fatalf("the stopped parent read %q", got)
	}
	s.completesPrompt("go on")
	s.heard(s.rig)
}

func (s *helpers) completesPrompt(text string) {
	s.t.Helper()
	if status, code := s.prompt(s.parent, contract.Prompt{Text: text}); status != http.StatusAccepted {
		s.t.Fatalf("prompt %q = %d %s", text, status, code)
	}
}

// The next Daemon delivers a report that the end of this one dropped.
func TestTheEndOfADaemonKeepsTheReportOfABackgroundHelper(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	onDir := func(cfg *testConfig) { cfg.DataDir = dir }
	s := newHelpers(t, 1, onDir)
	s.queued()
	ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
	defer cancel()
	if err := s.h.Close(ctx); err != nil {
		t.Fatal(err)
	}
	next, _ := newFuncRig(t, func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("ok"), nil }, onDir)
	s.heard(next)
	if files, err := filepath.Glob(filepath.Join(dir, scopeLockDir, "report-*")); err != nil || len(files) != 0 {
		t.Errorf("a Daemon that knows no other has the locks %q, %v", files, err)
	}
}

// The reports of helpers that end together reach the parent each once, also
// more than its queue holds and more than the cap on autonomous activity.
func TestEveryReportOfABatchReachesItsParent(t *testing.T) {
	t.Parallel()
	t.Run("while it works", func(t *testing.T) {
		t.Parallel()
		s := newHelpers(t, maxConcurrentSpawns, nil)
		close(s.release)
		s.reaches("ended helper", s.n, func() int { return s.n - s.h.slots.inUse() })
		if got := s.session(s.parent).Helpers; got == 0 {
			t.Error("no report is on its way, though the queue has no room for all")
		}
		close(s.answer)
		s.heard(s.rig)
	})
	t.Run("while it rests", func(t *testing.T) {
		t.Parallel()
		s := newHelpers(t, maxConcurrentSpawns, nil)
		close(s.answer)
		testkit.Eventually(t, "the parent rests", func() bool { return !s.h.isRunning(s.parent) })
		close(s.release)
		s.heard(s.rig)
	})
}

// The watch of the Sessions may fall behind and miss that a report was dropped.
func TestAReportDroppedUnseenIsSentAgain(t *testing.T) {
	t.Parallel()
	s := newHelpers(t, 1, nil)
	s.queued()
	helper := s.children()[0]
	s.h.reports.mu.Lock()
	s.h.reports.of[helper].message = "left while the watch was behind"
	s.h.reports.mu.Unlock()
	if code := s.stop(s.parent); code/100 != 2 {
		t.Fatalf("stop = %d", code)
	}
	testkit.Eventually(t, "the parent rests", func() bool { return s.runsEnded(s.parent, core.RunStatusCanceled) == 1 && !s.session(s.parent).Running })
	s.h.observe(core.EventsSkipped{Skipped: 1})
	s.completesPrompt("go on")
	s.heard(s.rig)
}

// A person who takes a report out of the queue has settled it.
func TestAReportTakenOutOfTheQueueIsNotSentAgain(t *testing.T) {
	t.Parallel()
	s := newHelpers(t, 1, nil)
	s.queued()
	child := s.children()[0]
	s.h.reports.mu.Lock()
	message := s.h.reports.of[child].message
	s.h.reports.mu.Unlock()
	if status := s.do(http.MethodDelete, strings.NewReplacer("{id}", s.parent, "{message}", string(message)).Replace(contract.RouteMessage), nil, nil); status/100 != 2 {
		t.Fatalf("take the message back = %d", status)
	}
	testkit.Eventually(t, "the helper is marked", func() bool { return s.metadata(child)[contract.SessionNotified] == "true" })
	close(s.answer)
	testkit.Eventually(t, "the parent rests", func() bool { return !s.session(s.parent).Running })
	s.h.reconcilePendingNotifies(s.parent)
	if got := s.reported(s.parent); len(got) != 0 || s.h.reports.pending(s.parent) != 0 {
		t.Errorf("the parent read %q", got)
	}
}

// A Session that every report wakes to start the next helper comes to rest: past
// the cap the call says why it started none, and no report is withheld.
func TestAWokenSessionStartsOnlySoManyHelpers(t *testing.T) {
	t.Parallel()
	const left = 2
	var refused atomic.Int32
	first := make(chan struct{})
	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		if strings.Contains(testkit.UserText(req), "bg-worker") {
			return after(ctx, first, "bg-done")
		}
		last := req.Messages[len(req.Messages)-1]
		if last.ToolResult == nil {
			next := spawnOf(t, fmt.Sprint("c", len(req.Messages)), contract.SpawnArgs{Prompt: "bg-worker", Mode: contract.SpawnModeNotify})
			return testkit.ToolCalls(next), nil
		}
		if strings.Contains(models.TextOf(last)+last.ToolResult.SafeError, "autonomous activity limit") {
			refused.Add(1)
		}
		return testkit.Text("started"), nil
	}, nil)
	parent := r.create(t.TempDir()).ID
	r.completes(parent, contract.Prompt{Text: "start"}, 1)
	for range maxAutoActivity - left {
		r.h.sessions.takeActivity(parent)
	}
	close(first)
	r.reaches("report", 1+left, func() int { return len(r.reported(parent)) })
	testkit.Eventually(t, "a refusal", func() bool { return refused.Load() == 1 })
	testkit.Eventually(t, "rest", func() bool { return !r.h.isRunning(parent) && r.h.reports.pending(parent) == 0 })
	if got := len(r.reported(parent)); got != 1+left {
		t.Errorf("the parent read %d reports, want %d", got, 1+left)
	}
	r.completes(parent, contract.Prompt{Text: "a person"}, 1+1+left+1)
	r.reaches("report", 1+left+1, func() int { return len(r.reported(parent)) })
}

// A person who writes to a conversation lets it write to its helpers again.
func TestAPersonsPromptLetsTheAgentWriteToItsHelpers(t *testing.T) {
	t.Parallel()
	r, _ := newFuncRig(t, func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("ok"), nil }, nil)
	parent, other := r.create(t.TempDir()).ID, r.create(t.TempDir()).ID
	result, err := r.h.runSpawn(t.Context(), models.ToolUse{SessionID: models.SessionID(parent), Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "work"})}, func(string) {})
	if err != nil || result.Status != models.ToolResultStatusOK {
		t.Fatalf("spawn = %+v, %v", result, err)
	}
	child := result.Metadata[contract.MetaSessionID]
	for range maxAutoActivity {
		r.h.sessions.takeActivity(child)
	}
	send := func() models.ToolResult {
		req, _ := validateSend(parent, contract.SendArgs{To: child, Message: "more"})
		got, _ := r.h.dispatchSend(t.Context(), parent, req)
		return got
	}
	r.completes(other, contract.Prompt{Text: "elsewhere"}, 1)
	if got := send(); got.Status != models.ToolResultStatusFailed {
		t.Errorf("a prompt to a stranger let it: %+v", got)
	}
	r.completes(parent, contract.Prompt{Text: "a person"}, 1)
	if got := send(); got.Status != models.ToolResultStatusOK {
		t.Errorf("after the person wrote to the parent: %s", got.SafeError)
	}
}
