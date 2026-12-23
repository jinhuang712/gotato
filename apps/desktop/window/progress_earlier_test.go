package window

import (
	"fmt"
	"image"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// planNow is the clock of the tests of the earlier plans.
var planNow = time.Date(2026, 12, 22, 14, 30, 0, 0, time.UTC)

// leftPlan is a plan the Agent left: its name, its last status, its steps with a
// letter each for their states, and how long before planNow it was last reported.
type leftPlan struct {
	name, status, marks string
	steps               []string
	ago                 time.Duration
}

// leftPlans are the earlier plans of the prototype, the oldest first.
var leftPlans = []leftPlan{
	{"Map the composer lifecycle", "The composer is mapped.", "ddddd",
		[]string{"Read the composer", "Trace its focus", "Trace its text", "List what it keeps", "Write the map"}, 20*time.Hour + 37*time.Minute},
	{"Check input method behavior", "The Mac is locked.", "ddbp",
		[]string{"Open the window", "Type with an input method", "Switch in the middle", "Compare the text"}, 20*time.Hour + 9*time.Minute},
	{"Reproduce the missing draft", "The draft is lost on a switch.", "ddd",
		[]string{"Write a draft", "Switch away", "Switch back"}, 72 * time.Minute},
	{"Persist the editor selection", "The run stopped while testing a multi-line selection.", "ddip",
		[]string{
			"Capture the selection on blur", "Restore the selected range when the editor opens",
			"Verify a selection spanning multiple lines", "Check the fallback for text edited elsewhere",
		}, 48 * time.Minute},
	{"Restore drafts after a restart", "Reopening the app restores both unsent drafts.", "dddd",
		[]string{"Reproduce draft loss after a restart", "Save each draft before shutdown", "Restore saved drafts on launch", "Reopen two conversations and verify their text"}, 24 * time.Minute},
}

// leaves has the Agent report a plan at its time.
func (k *talk) leaves(p leftPlan) {
	k.at = planNow.Add(-p.ago)
	var steps []contract.Step
	for i, mark := range p.marks {
		steps = append(steps, contract.Step{Label: p.steps[i], State: stepMarks[mark]})
	}
	k.updates(contract.SessionUpdate{Title: p.name, Status: p.status, Steps: steps})
	k.at = planNow
}

// earlierView is the expanded Progress over earlier plans and a present one with
// a letter for each step, or none.
func earlierView(t *testing.T, left []leftPlan, marks string) *talk {
	t.Helper()
	return earlierViewAt(t, planNow, left, marks)
}

// earlierViewAt is earlierView opened at a time after planNow.
func earlierViewAt(t *testing.T, now time.Time, left []leftPlan, marks string) *talk {
	t.Helper()
	k := newTalk(t)
	k.app.cfg.Now = func() time.Time { return now }
	k.tt.Resize(snapWidth, snapHeight)
	k.app.convs.sessions.Set([]contract.SessionInfo{{ID: "s1", Title: "Conversation drafts"}})
	k.at = planNow
	k.asks("Keep the drafts")
	for _, p := range left {
		k.leaves(p)
	}
	k.plans(draftSteps, marks, draftStatus)
	k.app.panes.openInspection(inspectionTarget{card: cardProgress})
	settle(k.tt)
	return k
}

func (k *talk) clicks(names ...string) {
	k.t.Helper()
	for _, name := range names {
		if err := k.tt.Click(name); err != nil {
			k.t.Fatalf("%v in %q", err, k.tt.Texts())
		}
		settle(k.tt)
	}
}

func (k *talk) escapes() {
	k.tt.Key(0, ui.KeyEscape)
	settle(k.tt)
}

// wantSays fails unless the window shows every text.
func (k *talk) wantSays(when string, texts ...string) {
	k.t.Helper()
	for _, text := range texts {
		if k.standing(text) == 0 {
			k.t.Errorf("%s: the window shows no %q: %q", when, text, k.tt.Texts())
		}
	}
}

// wantOmits fails when the window shows any of the texts.
func (k *talk) wantOmits(when string, texts ...string) {
	k.t.Helper()
	for _, text := range texts {
		if k.standing(text) > 0 {
			k.t.Errorf("%s: the window shows %q: %q", when, text, k.tt.Texts())
		}
	}
}

func TestEarlierState(t *testing.T) {
	for marks, want := range map[string]planState{"ddd": planDone, "dbp": planBlocked, "dbi": planBlocked, "dip": planStopped, "ppp": planStopped, "ddp": planStopped} {
		var steps []timeline.Step
		for _, mark := range marks {
			steps = append(steps, timeline.Step{State: timeline.StepState(stepMarks[mark])})
		}
		if got := earlierState(steps); got != want {
			t.Errorf("%s was left as %v, want %v", marks, got, want)
		}
	}
}

// Up to three earlier plans stand under the present one, the newest first, and
// the way to all of them only when there are more.
func TestEarlierPlansUnderThePlan(t *testing.T) {
	for count := range len(leftPlans) + 1 {
		k := earlierView(t, leftPlans[:count], "dddippp")
		if count > 0 {
			k.wantSays("the section", "Earlier plans")
		} else {
			k.wantOmits("the section", "Earlier plans")
		}
		if count > earlierShown {
			k.wantSays("the way to all", "Show all")
		} else {
			k.wantOmits("the way to all", "Show all")
		}
		order := []string{draftSteps[6], "Completed steps", draftSteps[0]}
		for i, p := range slices.Backward(leftPlans[:count]) {
			if i < count-earlierShown {
				k.wantOmits(fmt.Sprint(count, " plans"), p.name)
				continue
			}
			k.wantSays(fmt.Sprint(count, " plans"), p.name)
			order = append(order, p.name)
		}
		k.inOrder(order...)
	}
	k := earlierView(t, leftPlans, "dddippp")
	k.wantSays("counts and times", "5", "4 / 4", "2 / 4", "3 / 3", "14:06", "13:42", "13:18")
}

// A click opens a plan in place, a second one closes it, and one is open at a
// time.
func TestAnEarlierPlanOpensInPlace(t *testing.T) {
	k := earlierView(t, leftPlans, "dddippp")
	k.tt.Resize(snapWidth, 2*snapHeight)
	settle(k.tt)
	first, second := leftPlans[4], leftPlans[3]
	k.wantOmits("closed", first.status, "Today · 14:06")
	k.clicks(first.name)
	k.wantSays("open", append([]string{"Completed", "Today · 14:06", first.status}, first.steps...)...)
	k.inOrder(append([]string{first.name, first.status}, first.steps...)...)
	k.clicks(second.name)
	k.wantSays("another open", "Stopped", "Today · 13:42", second.status, second.steps[2])
	k.wantOmits("another open", first.status, first.steps[0])
	k.clicks(second.name)
	k.wantOmits("closed again", second.status, second.steps[0], "Stopped")
}

func TestEarlierTimes(t *testing.T) {
	zone := time.FixedZone("east", 8*3600)
	now := time.Date(2026, 1, 3, 0, 30, 0, 0, zone)
	for at, want := range map[time.Time]string{
		now.Add(-20 * time.Minute):       "Today · 00:10",
		now.Add(-40 * time.Minute).UTC(): "Yesterday · 23:50",
		now.Add(-49 * time.Hour):         "Jan 1 · 00:30",
		now.Add(-6 * 24 * time.Hour):     "Dec 28 2025 · 00:30",
	} {
		if want == "Jan 1 · 00:30" {
			at = time.Date(2026, 1, 1, 0, 30, 0, 0, zone)
		}
		if got := dayText(at, now) + " · " + hourText(at, now); got != want {
			t.Errorf("%v reads %q, want %q", at, got, want)
		}
	}
	k := earlierView(t, []leftPlan{{"Old", "", "d", []string{"a"}, 30 * day}, {"Late", "", "d", []string{"b"}, day}}, "dip")
	k.wantSays("dates in the rows", "Nov 22", "Yesterday")
}

// Show all opens the history by day, with the state of each plan in words.
func TestProgressHistory(t *testing.T) {
	k := earlierView(t, leftPlans, "dddippp")
	k.clicks("Show all")
	k.wantOmits("the history", "Up next", "Earlier plans")
	k.wantSays("the history", "In progress", "3 / 7", "Stopped", "Blocked", "Completed", "14:06", "18:21", "17:53")
	k.inOrder("Today", leftPlans[4].name, leftPlans[3].name, leftPlans[2].name, "Yesterday", leftPlans[1].name, leftPlans[0].name)
	k.clicks(leftPlans[1].name)
	k.wantSays("an open plan", append([]string{leftPlans[1].status}, leftPlans[1].steps...)...)
	k.clicks(leftPlans[3].name)
	k.wantOmits("another open plan", leftPlans[1].status)
	k.wantSays("another open plan", leftPlans[3].status)
	for _, back := range []string{"Current", "Back to the current plan"} {
		k.clicks(back)
		k.wantSays(back, "Up next", "Earlier plans")
		k.clicks("Show all")
	}
}

// The present plan is at the scroll place it was left at.
func TestTheHistoryKeepsThePlace(t *testing.T) {
	k := earlierView(t, leftPlans, "dddippp")
	k.tt.Resize(snapWidth, shortHeight)
	settle(k.tt)
	k.tt.Scroll(ui.Point{X: snapWidth / 2, Y: shortHeight / 2}, 0, 5000)
	settle(k.tt)
	before := k.mustBox("Show all")
	k.clicks("Show all", "Current")
	if after := k.mustBox("Show all"); after != before {
		t.Errorf("the page moved from %v to %v", before, after)
	}
}

// An open plan stays open and where it is as the present plan changes, in both
// parts, also when a new plan pushes it out of the newest three, as long as the
// part is long enough to scroll.
func TestAnOpenPlanStaysInPlace(t *testing.T) {
	for _, history := range []bool{false, true} {
		k := earlierView(t, leftPlans, "dddippp")
		if history {
			k.clicks("Show all")
			k.tt.Resize(snapWidth, 480)
			settle(k.tt)
		}
		open := leftPlans[2]
		k.clicks(open.name)
		before := k.mustBox(open.status)
		same := func(when string) {
			t.Helper()
			settle(k.tt)
			if after := k.mustBox(open.status); after.Y-before.Y > 1 || before.Y-after.Y > 1 {
				t.Errorf("history %v, %s: the open plan moved from %v to %v", history, when, before, after)
			}
		}
		k.plans(draftSteps, "ddbippp", "Another line.")
		same("a step")
		k.plans([]string{"One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven", "Twelve", "Thirteen"}, "ippppppppppp", "A new plan.")
		same("a new plan")
	}
}

// With no present plan the view opens in the history, and the card stays as the
// way to it.
func TestAClearedPlanKeepsItsHistory(t *testing.T) {
	for place, says := range map[string]string{placeComposer: "2 earlier plans", placeSidebar: "earlier"} {
		k := earlierView(t, leftPlans[:1], "dddippp")
		k.app.cards.setCard(CardPref{Name: cardProgress, Place: place, Size: cardLarge})
		k.app.panes.collapseInspection()
		k.plans(nil, "", "")
		settle(k.tt)
		k.wantSays("the card "+place, says)
		k.clicks("Progress card")
		k.wantSays("the view", "Today", "Yesterday", "Conversation drafts", leftPlans[0].name)
		k.wantOmits("the view", "No active plan", "Earlier plans", "Back to the current plan")
		k.clicks("Current")
		k.wantSays("the present plan", "No active plan", "Earlier plans")
		k.clicks(leftPlans[0].name)
		k.escapes()
		k.escapes()
		if k.app.panes.showsContext() {
			t.Errorf("%s: escape leaves the view open: %q", place, k.tt.Texts())
		}
	}
	k := newTalk(t)
	k.plans(nil, "", "")
	if k.app.cards.speaks(cardProgress) {
		t.Error("the card shows with no plan at all")
	}
}

// Escape closes the open plan, then the history, then the view.
func TestEscapeLeavesTheHistoryStepByStep(t *testing.T) {
	k := earlierView(t, leftPlans, "dddippp")
	k.clicks("Show all", leftPlans[4].name)
	k.escapes()
	k.wantOmits("once", leftPlans[4].status)
	k.wantSays("once", "Yesterday")
	k.escapes()
	k.wantSays("twice", "Up next")
	k.escapes()
	if k.app.panes.showsContext() {
		t.Errorf("the third leaves the view open: %q", k.tt.Texts())
	}
}

// Reading the history asks the Daemon for nothing and changes no plan.
func TestTheHistoryOnlyReads(t *testing.T) {
	k := earlierView(t, leftPlans, "dddippp")
	before, prompts := k.app.convs.semantic(), len(k.daemon.prompts)
	k.clicks("Show all", leftPlans[3].name, leftPlans[3].name, "Current", leftPlans[4].name)
	after := k.app.convs.semantic()
	if !slices.Equal(after.Steps, before.Steps) || after.Status != before.Status || len(k.daemon.prompts) != prompts ||
		k.app.convs.byID["s1"].state().Head() != k.number {
		t.Errorf("the plan is %+v after %+v, with %d prompts", after, before, len(k.daemon.prompts)-prompts)
	}
}

// A plan of today is one of yesterday once midnight has passed.
func TestEarlierPlansFollowTheDay(t *testing.T) {
	// The clock runs in frames, so the view opens just before midnight.
	const left = 5 * time.Second
	midnight := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	k := earlierViewAt(t, midnight.Add(-left), leftPlans, "dddippp")
	k.clicks(leftPlans[4].name)
	k.wantSays("before midnight", "Today · 14:06")
	k.app.cfg.Now = func() time.Time { return midnight }
	k.tt.Advance(left)
	settle(k.tt)
	k.wantSays("after midnight", "Yesterday · 14:06")
	k.wantOmits("after midnight", "14:06", "Today · 14:06")
	k.clicks("Show all")
	k.wantSays("the history after midnight", "Yesterday", "Dec 21")
}

// At a narrow window a row gives up its bar and its state, not its name, and the
// open plan says the state.
func TestEarlierPlansNarrow(t *testing.T) {
	const width = 480
	k := earlierView(t, leftPlans, "dddippp")
	k.tt.Resize(width, snapHeight)
	settle(k.tt)
	k.clicks("Show all")
	k.wantOmits("the rows", "Blocked")
	k.clicks(leftPlans[1].name)
	k.wantSays("the open plan", "Blocked", "Yesterday · 18:21")
	for _, text := range []string{leftPlans[1].name, leftPlans[1].steps[0], "2 / 4", "Back to the current plan"} {
		if box := k.mustBox(text); box.X < 0 || box.X+box.W > width {
			t.Errorf("%q is cut: %v", text, box)
		}
	}
}

func TestSnapshotExpandedProgressHistory(t *testing.T) {
	at := image.Pt(snapWidth, snapHeight)
	for _, tc := range []struct {
		name, marks string
		left        []leftPlan
		clicks      []string
		size        image.Point
	}{
		{"earlier", "dddippp", leftPlans[2:], nil, at},
		{"earlier-all", "dddippp", leftPlans, nil, at},
		{"earlier-open", "dddippp", leftPlans, []string{leftPlans[4].name}, at},
		{"history", "dddippp", leftPlans, []string{"Show all"}, at},
		{"history-open", "dddippp", leftPlans, []string{"Show all", leftPlans[3].name}, at},
		{"history-blocked", "dddippp", leftPlans, []string{"Show all", leftPlans[1].name}, at},
		{"cleared", "", leftPlans, nil, at},
		{"cleared-current", "", leftPlans, []string{"Current"}, at},
		{"history-narrow", "dddippp", leftPlans, []string{"Show all", leftPlans[3].name}, image.Pt(480, snapHeight)},
		{"earlier-narrow", "dddippp", leftPlans, []string{leftPlans[4].name}, image.Pt(480, 1100)},
	} {
		k := earlierView(t, tc.left, tc.marks)
		snapEach(t, "progress-"+tc.name, tc.size, k.app.View, func(tt *ui.Tester) {
			settle(tt)
			for _, name := range tc.clicks {
				if err := tt.Click(name); err != nil {
					t.Fatal(err)
				}
				settle(tt)
			}
		})
	}
	for place, name := range map[string]string{placeComposer: "composer", placeSidebar: "sidebar"} {
		k := earlierView(t, leftPlans, "")
		k.app.panes.collapseInspection()
		k.app.cards.setCard(CardPref{Name: cardProgress, Place: place, Size: cardLarge})
		snapEach(t, "progress-cleared-card-"+name, at, k.app.View, settle)
	}
}
