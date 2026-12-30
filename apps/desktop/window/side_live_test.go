package window

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// invoiceEvents are the Events of the design sheet's Run, which started 2
// minutes before fixedNow: it wrote a text, reported 3 steps of 5 done, read a
// file and answered.
func invoiceEvents(t *testing.T) []core.Event {
	t.Helper()
	steps := contract.SessionUpdate{Steps: []contract.Step{
		{Label: "找出发票", State: contract.StepDone}, {Label: "按月分开", State: contract.StepDone}, {Label: "改名字", State: contract.StepDone},
		{Label: "核对金额和日期", State: contract.StepInProgress}, {Label: "做一张表", State: contract.StepPending}}}
	said := models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "五月的发票分好了，\n正在核对**金额**。"}
	model := testkit.NewFakeModel(
		append(testkit.Script{said}, testkit.ToolCalls(call(t, "c1", contract.ToolUpdateSession, steps))...),
		testkit.ToolCalls(call(t, "c2", contract.ToolRead, contract.ReadArgs{Path: "/Users/sam/发票/2026-05.pdf"})),
		testkit.Text("全部核对好了。"))
	ctx := context.Background()
	session, err := core.NewSession(ctx, core.WithModel(model), core.WithTools(sampleTools()...))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(session)
	if _, err := session.Prompt(ctx, models.UserMessage("整理发票")); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	events := recorder.Events()
	for i, e := range events {
		if started, ok := e.(core.RunStarted); ok {
			started.Time = fixedNow.Add(-2 * time.Minute)
			events[i] = started
		}
	}
	return events
}

// readingAt is the place right after the Event that starts the read.
func readingAt(events []core.Event) int {
	return 1 + slices.IndexFunc(events, func(e core.Event) bool {
		started, ok := e.(core.ToolStarted)
		return ok && started.ToolID == contract.ToolRead
	})
}

// runningList lists the Session "s1", running or not.
func runningList(running bool) []contract.SessionInfo {
	return []contract.SessionInfo{{ID: "s1", Title: "整理发票", UpdatedAt: fixedNow.Add(-time.Minute), Running: running}}
}

// unopened is a rig whose list says "s1" runs, which the person never opened,
// with the Watcher the window follows it with.
func unopened(t *testing.T) (*rig, Watcher) {
	t.Helper()
	r, _ := sideRig(t)
	r.daemon.held = make(chan Watcher, 4)
	r.app.convs.sessions.hear(runningList(true))
	r.tt.Frame()
	return r, <-r.daemon.held
}

// The card of a conversation the person never opened says what its Run does,
// opening it shows the conversation at once and at its end, the card says
// what the Run came to as its Events end, before the list does, and the
// conversation is let go once the list says the Run is over.
func TestARunningConversationIsFollowedUnopened(t *testing.T) {
	r, w := unopened(t)
	events := invoiceEvents(t)
	at := readingAt(events)
	for _, e := range events[:at] {
		w.Apply(e)
	}
	w.CaughtUp()
	cv := r.app.convs.byID["s1"]
	r.applied(cv)
	for _, want := range []string{"核对金额和日期", "3 of 5 steps done", "2 min"} {
		if !r.tt.HasExactText(want) {
			t.Errorf("the card does not say %q: %q", want, r.tt.Texts())
		}
	}
	r.app.open("s1")
	r.tt.Frame()
	if !r.shows("五月的发票分好了") || !cv.read.Peek() || r.app.convs.byID["s1"] != cv {
		t.Errorf("the conversation does not show as it opens: %q", r.tt.Texts())
	}
	settle(r.tt)
	if !cv.view.list.AtEnd() || cv.version.Peek() != "" {
		t.Error("the conversation did not open at its end")
	}
	if len(r.daemon.held) != 0 {
		t.Error("opening the conversation followed it a second time")
	}
	r.app.startNew()
	settle(r.tt)
	for _, e := range events[at:] {
		w.Apply(e)
	}
	r.applied(cv)
	if cv.feed == nil || !r.tt.HasExactText("Done") || !r.tt.HasExactText("全部核对好了。") || r.shows("Working") {
		t.Errorf("the card does not say what the Run came to as its Events end: %q", r.tt.Texts())
	}
	r.app.convs.sessions.hear(runningList(false))
	r.applied(cv)
	if cv.feed != nil || len(cv.live.Peek().Items()) != 0 {
		t.Error("the conversation is still followed after its Run ended")
	}
}

// A conversation listed as running whose history ends before its Run starts
// is not let go.
func TestAFollowWaitsForTheRunToStart(t *testing.T) {
	r, w := unopened(t)
	w.CaughtUp()
	cv := r.app.convs.byID["s1"]
	r.applied(cv)
	if cv.feed == nil {
		t.Error("the conversation was let go before its Run started")
	}
}

// A follow that fails leaves the card with its title and its mark, says no
// problem, also not once the conversation opens, and is made again then.
func TestAFailedFollowSaysNothing(t *testing.T) {
	r, _ := sideRig(t)
	ends := func(err error) {
		r.daemon.mu.Lock()
		defer r.daemon.mu.Unlock()
		r.daemon.gone = err
	}
	ends(errors.New("no such Session"))
	r.app.convs.sessions.hear(runningList(true))
	cv := r.app.convs.byID["s1"]
	r.until("the follow ends", func() bool { return cv.feed == nil })
	if !r.shows("整理发票") || !r.shows("Running") || r.shows("Working") || r.shows("no such") {
		t.Errorf("the window shows %q", r.tt.Texts())
	}
	ends(nil)
	r.app.open("s1")
	r.until("the conversation is read", func() bool { return cv.read.Peek() && cv.feed != nil })
	if r.shows("no such") || cv.down.Peek() || cv.problem.Peek() != "" {
		t.Errorf("the open conversation shows %q", r.tt.Texts())
	}
}

// The text of a reply that streams makes nothing of the sidebar anew: a card
// shows only what is written to its end.
func TestACardIgnoresAStreamingText(t *testing.T) {
	r, w := unopened(t)
	r.app.prefs.change(func(p *Prefs) { p.SideSize = sideFull })
	events := invoiceEvents(t)
	last := len(events)
	for i, e := range events {
		if _, ok := e.(core.ReplyStarted); ok {
			last = i
		}
	}
	for _, e := range events[:last+1] {
		w.Apply(e)
	}
	w.CaughtUp()
	cv := r.app.convs.byID["s1"]
	started, ok := events[last].(core.ReplyStarted)
	if !ok {
		t.Fatal("no reply starts")
	}
	delta := func() {
		w.Apply(core.TextDelta{Header: core.NewHeader("s1", started.RunID, 0), MessageID: started.MessageID, Text: "word "})
		r.applied(cv)
	}
	delta()
	if !r.shows("五月的发票分好了，正在核对金额。") || !r.shows("核对金额和日期") {
		t.Fatalf("the card shows %q", r.tt.Texts())
	}
	before := r.tt.Stats().Made
	for range 20 {
		delta()
	}
	if made := r.tt.Stats().Made - before; made != 0 {
		t.Errorf("20 deltas made %d elements", made)
	}
}

// sideSays are the texts of the sidebar: those before its Settings button.
func sideSays(r *rig) []string {
	texts := r.tt.Texts()
	return texts[:max(slices.Index(texts, "Settings"), 0)]
}

// The card of a Run keeps its age past an hour while nothing else
// changes.
func TestTheAgeOfARunGoesOnPastAnHour(t *testing.T) {
	k := newTalk(t)
	now := fixedNow
	k.app.cfg.Now = func() time.Time { return now }
	k.at = fixedNow
	k.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", UpdatedAt: fixedNow, Running: true}})
	k.asks("A question")
	gone := func(to time.Duration) {
		for step := time.Minute; now.Sub(fixedNow) < to; {
			now = now.Add(step)
			k.tt.Advance(step)
		}
		settle(k.tt)
	}
	for _, c := range []struct {
		after time.Duration
		want  string
	}{{59 * time.Minute, "59 min"}, {time.Hour, "1 hr 00 min"}, {2*time.Hour - time.Minute, "1 hr 59 min"}, {2 * time.Hour, "2 hr 00 min"}, {3*time.Hour + 5*time.Minute, "3 hr 05 min"}} {
		gone(c.after)
		if !slices.Contains(sideSays(k.rig), c.want) {
			t.Errorf("%v into the Run the sidebar says %q, want %s", c.after, sideSays(k.rig), c.want)
		}
	}
}

// The list and the Events of a conversation come apart, and the Events come
// first: a card whose list still names the Run before says that a Run goes
// once its Events start one, and what that Run came to once they end it,
// never what the Run before answered.
func TestACardFollowsTheEventsAheadOfTheList(t *testing.T) {
	r, _ := sideRig(t)
	before := fixedNow.Add(-time.Hour)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "整理发票", UpdatedAt: before,
		Last: &contract.LastRun{Status: string(core.RunStatusCompleted), StartedAt: before.Add(-time.Minute), EndedAt: before, Reply: "The answer before."}}})
	r.app.open("s1")
	settle(r.tt)
	says := func(text string) bool { return slices.Contains(sideSays(r), text) }
	if !says("The answer before.") {
		t.Fatalf("the card does not say what the list says: %q", sideSays(r))
	}
	events := invoiceEvents(t)
	at := readingAt(events)
	for _, e := range events[:at] {
		r.feed(e)
	}
	settle(r.tt)
	if !says("核对金额和日期") || says("The answer before.") {
		t.Errorf("the card of a Run that goes says what the Run before answered: %q", sideSays(r))
	}
	// The answer shows before the Run is over, so the text alone does not say that it is.
	for _, e := range events[at:] {
		r.feed(e)
	}
	settle(r.tt)
	if !says("全部核对好了。") || says("The answer before.") || says("核对金额和日期") {
		t.Errorf("the card of a Run that ended says something else too: %q", sideSays(r))
	}
}

// Dock activity follows every Session, including those outside the open folder.
func TestDockFollowsAllRunningSessions(t *testing.T) {
	a := sampleApp()
	a.convs.sessions.hear(nil)
	var changes []bool
	a.cfg.SetRunning = func(running bool) { changes = append(changes, running) }
	tt := ui.NewTesterWith(a.View, snapWidth, snapHeight, ui.TesterOptions{})
	for _, list := range [][]contract.SessionInfo{
		{{ID: "a"}, {ID: "b", Running: true}},
		{{ID: "a", Running: true}, {ID: "b", Running: true}},
		{{ID: "a", Running: true}},
		{{ID: "a"}},
		{{ID: "a", Running: true}},
	} {
		a.convs.sessions.hear(list)
		tt.Frame()
	}
	a.link.Set(linkRetrying)
	tt.Frame()
	if !slices.Equal(changes, []bool{false, true, false, true, false}) {
		t.Fatalf("Dock changes %v", changes)
	}
}

// A running timer ticks each minute, including across hour and day boundaries.
func TestUntilAgeChange(t *testing.T) {
	for _, d := range []time.Duration{0, 59*time.Minute + 50*time.Second, time.Hour, 23*time.Hour + 10*time.Minute, day, 6*day + 20*time.Hour, week} {
		change := untilAgeChange(d)
		if change <= 0 || change > time.Minute || runDuration(d) != runDuration(d+change-1) || runDuration(d) == runDuration(d+change) {
			t.Errorf("timer after %v changes in %v", d, change)
		}
	}
}

// The open conversation retains its timeline on a failed follow. A later
// Run in the list must not inherit that timeline's start or activity.
func TestSidebarDropsTheClockOfAFailedFollow(t *testing.T) {
	a := cardApp(t, Prefs{})
	c := a.convs
	s := c.sessions.Peek()[0]
	cv := c.byID[s.ID]
	if c.live(s).since.IsZero() || len(c.runStarts()) != 1 {
		t.Fatal("missing the running clock")
	}
	cv.unread.Set("lost the stream")
	if got := c.live(s); got != (liveFacts{}) || len(c.runStarts()) != 0 {
		t.Errorf("a cut stream still supplies a clock or activity: %+v", got)
	}
}

// A conversation whose sub-agents work on after its Run is not done: its card in the
// sidebar says that they work, and shows the result once they are done.
func TestACardIsNotDoneWhileSubAgentsWork(t *testing.T) {
	r := newRig(t)
	at := r.app.cfg.Now()
	session := contract.SessionInfo{ID: "s1", Title: "A task", UpdatedAt: at, Last: &contract.LastRun{Status: "completed", StartedAt: at, EndedAt: at, Reply: "The tests go on."}}
	for helpers, want := range map[int]string{3: "3 sub-agents work", 1: "1 sub-agent works", 0: "Done"} {
		session.Helpers = helpers
		r.app.convs.sessions.hear([]contract.SessionInfo{session, {ID: "s2", Title: "Another"}})
		settle(r.tt)
		if !r.shows(want) || r.shows("Running") != (helpers > 0) || !r.shows("The tests go on.") {
			t.Errorf("with %d sub-agents at work the card shows %q", helpers, r.tt.Texts())
		}
	}
}
