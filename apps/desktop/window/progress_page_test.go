package window

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// draftSteps is the plan of the prototype.
var draftSteps = []string{
	"Trace how the composer saves a draft",
	"Store text and attachments by conversation",
	"Save the draft before switching conversations",
	"Restore the draft when switching back",
	"Check Chinese input during a switch",
	"Test reopening a conversation after restart",
	"Run the Desktop checks",
}

const (
	draftStatus  = "Checking that the cursor returns to its previous position."
	blockedWhy   = "The Mac needs to be unlocked to test the input method."
	finishStatus = "All the draft recovery checks passed."
)

var stepMarks = map[rune]contract.StepState{'d': contract.StepDone, 'i': contract.StepInProgress, 'b': contract.StepBlocked, 'p': contract.StepPending}

// plans has the Agent report a list of steps, one letter of marks a step: done,
// in progress, blocked or pending.
func (k *talk) plans(labels []string, marks, status string) {
	steps := []contract.Step{}
	for i, mark := range marks {
		steps = append(steps, contract.Step{Label: labels[i], State: stepMarks[mark]})
	}
	k.updates(contract.SessionUpdate{Title: "Conversation drafts", Status: status, Steps: steps})
}

// planView is a conversation whose Agent reported a plan, with the expanded
// Progress open over it.
func planView(t *testing.T, labels []string, marks, status string) *talk {
	t.Helper()
	k := newTalk(t)
	// Keep the step label unique to Progress when looking it up by text.
	k.app.prefs.change(func(p *Prefs) { p.SideSize = sideMinimal })
	k.tt.Resize(snapWidth, snapHeight)
	k.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "Conversation drafts"}})
	k.asks("Keep the drafts")
	k.plans(labels, marks, status)
	k.app.panes.showInspection(inspectionTarget{card: cardProgress})
	settle(k.tt)
	return k
}

// stops ends the Run as the person stopping it does.
func (k *talk) stops() {
	k.feed(core.RunEnded{Header: k.head(), Status: core.RunStatusCanceled})
	settle(k.tt)
}

// standing counts the texts on screen that are exactly want.
func (r *rig) standing(want string) int {
	n := 0
	for _, text := range r.tt.Texts() {
		if text == want {
			n++
		}
	}
	return n
}

// inOrder reports the first of the texts that does not stand under the one
// before it.
func (r *rig) inOrder(texts ...string) {
	r.t.Helper()
	last := float32(-1)
	for _, text := range texts {
		box, ok := r.tt.Find(text)
		if !ok || box.Y <= last {
			r.t.Errorf("%q is missing or out of order: %v %v after %v", text, ok, box.Y, last)
		}
		last = box.Y
	}
}

func TestExpandedProgressStates(t *testing.T) {
	for _, tc := range []struct {
		name, marks, status, word, heading string
		stopped                            bool
	}{
		{"running", "dddippp", draftStatus, "In progress", draftSteps[3], false},
		{"blocked", "ddddbpp", blockedWhy, "Blocked", draftSteps[4], false},
		{"pending", "ppppppp", "", "Pending", "", false},
		{"stopped", "dddippp", draftStatus, "Stopped", draftSteps[3], true},
		{"done", "ddddddd", finishStatus, "Completed", "All steps complete", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := planView(t, draftSteps, tc.marks, tc.status)
			if tc.stopped {
				k.stops()
			}
			done := strings.Count(tc.marks, "d")
			for _, want := range []string{tc.word, fmt.Sprintf("%d of %d", done, len(tc.marks)), "completed", tc.heading, tc.status} {
				if want != "" && !k.shows(want) {
					t.Errorf("no %q in %q", want, k.tt.Texts())
				}
			}
			if k.shows("Stopped") != tc.stopped {
				t.Errorf("stopped: %q", k.tt.Texts())
			}
			for _, label := range draftSteps[:len(tc.marks)] {
				if n := k.standing(label); n != 1 {
					t.Errorf("%q stands %d times", label, n)
				}
			}
		})
	}
}

func TestExpandedProgressOrder(t *testing.T) {
	k := planView(t, draftSteps, "dddippp", draftStatus)
	k.inOrder("In progress", "Steps completed", draftSteps[3], draftStatus,
		"Up next", draftSteps[4], draftSteps[5], draftSteps[6],
		"Completed steps", draftSteps[0], draftSteps[1], draftSteps[2])
}

func TestExpandedProgressLeavesOutEmptySections(t *testing.T) {
	k := planView(t, draftSteps, "ddddddi", "")
	if k.shows("Up next") {
		t.Errorf("nothing is pending: %q", k.tt.Texts())
	}
	k.plans(draftSteps, "ipppppp", "")
	if _, ok := k.tt.Find("Completed steps"); ok {
		t.Errorf("nothing is done: %q", k.tt.Texts())
	}
}

// With no step under way the view has no heading, and nothing keeps its room.
func TestExpandedProgressWithNoStepUnderWay(t *testing.T) {
	k := planView(t, draftSteps, "dppp", "")
	bar, next := k.mustBox("Steps completed"), k.mustBox("Up next")
	if room := next.Y + next.H/2 - bar.Y - bar.H; room != progressSectionOver+controlHeight/2 {
		t.Errorf("%v from the bar to the middle of Up next", room)
	}
}

func (k *talk) mustBox(text string) ui.Rect {
	k.t.Helper()
	box, ok := k.tt.Find(text)
	if !ok {
		k.t.Fatalf("no %q in %q", text, k.tt.Texts())
	}
	return box
}

func TestExpandedProgressBlockedSteps(t *testing.T) {
	k := planView(t, draftSteps, "ddbippp", draftStatus)
	// A blocked step beside the one under way stands between it and the rest.
	k.inOrder(draftSteps[3], draftStatus, draftSteps[2], "Up next")
	if !k.shows("In progress") || k.standing(draftSteps[2]) != 1 {
		t.Errorf("%q", k.tt.Texts())
	}
	// Blocked with no explanation: the step is the heading, with nothing under.
	k = planView(t, draftSteps, "ddbpppp", "")
	if !k.shows("Blocked") || k.standing(draftSteps[2]) != 1 {
		t.Errorf("%q", k.tt.Texts())
	}
	k.inOrder("Blocked", draftSteps[2], "Up next", draftSteps[3])
}

func TestExpandedProgressFolds(t *testing.T) {
	k := planView(t, draftSteps, "dddippp", draftStatus)
	click := func() {
		if err := k.tt.Click("Completed steps"); err != nil {
			t.Fatal(err)
		}
		settle(k.tt)
	}
	click()
	if k.shows(draftSteps[0]) {
		t.Fatalf("folded: %q", k.tt.Texts())
	}
	// A new report is followed, and the fold stays.
	k.plans(draftSteps, "ddddipp", "Switching conversations.")
	if k.standing(draftSteps[4]) != 1 || !k.shows("4 of 7") || !k.shows("Switching conversations.") || k.shows(draftSteps[3]) {
		t.Errorf("after a report: %q", k.tt.Texts())
	}
	click()
	k.inOrder(draftSteps[4], "Completed steps", draftSteps[0], draftSteps[3])
}

// The person's place in a long plan holds as the Agent reports.
func TestExpandedProgressKeepsItsScroll(t *testing.T) {
	labels := longSteps()
	k := planView(t, labels, "dddd"+"i"+strings.Repeat("p", 15), draftStatus)
	k.tt.Resize(snapWidth, shortHeight)
	settle(k.tt)
	k.tt.Scroll(ui.Point{X: snapWidth / 2, Y: shortHeight / 2}, 0, 200)
	settle(k.tt)
	before := k.mustBox("In progress")
	if before.Y > inspectionHeadTall {
		t.Fatalf("the view did not scroll: %v", before)
	}
	k.plans(labels, "ddddd"+"i"+strings.Repeat("p", 14), draftStatus)
	if after := k.mustBox("In progress"); after != before {
		t.Errorf("the view moved from %v to %v", before, after)
	}
}

func TestExpandedProgressDone(t *testing.T) {
	k := planView(t, draftSteps, "dddippp", draftStatus)
	k.plans(draftSteps, "ddddddd", finishStatus)
	if _, fold := k.tt.Find("Completed steps"); fold || k.shows("Up next") {
		t.Errorf("done: %q", k.tt.Texts())
	}
	k.inOrder(append([]string{"All steps complete", finishStatus}, draftSteps...)...)
	// A plan that is done when its Run is stopped stays done.
	k.stops()
	if k.shows("Stopped") || !k.shows("All steps complete") {
		t.Errorf("done and stopped: %q", k.tt.Texts())
	}
}

// Stopping a Run leaves the steps as they were last reported, and the next Run
// takes the notice away.
func TestExpandedProgressStopped(t *testing.T) {
	k := planView(t, draftSteps, "dddippp", draftStatus)
	k.stops()
	k.inOrder("Stopped", draftSteps[3], draftStatus, "Up next", draftSteps[4], "Completed steps", draftSteps[0])
	k.asks("Go on")
	if k.shows("Stopped") || !k.shows("In progress") {
		t.Errorf("the next Run: %q", k.tt.Texts())
	}
}

// A step left in progress is not under way once its Run is over, however it
// ended. A plan that waits for its first step or that is blocked still says so.
func TestExpandedProgressAfterItsRun(t *testing.T) {
	for marks, want := range map[string]string{"dddippp": "Stopped", "ppppppp": "Pending", "ddddbpp": "Blocked"} {
		for _, status := range []core.RunStatus{core.RunStatusCompleted, core.RunStatusFailed} {
			k := planView(t, draftSteps, marks, draftStatus)
			k.feed(core.RunEnded{Header: k.head(), Status: status})
			settle(k.tt)
			if k.shows("In progress") || !k.shows(want) {
				t.Errorf("%s after a Run that %s: %q, want %q", marks, status, k.tt.Texts(), want)
			}
		}
	}
}

func TestExpandedProgressWithNoSteps(t *testing.T) {
	k := planView(t, draftSteps, "dddippp", draftStatus)
	k.plans(nil, "", "")
	if !k.shows("No active plan") || k.shows("Up next") || k.shows("completed") {
		t.Errorf("no steps: %q", k.tt.Texts())
	}
}

func TestExpandedProgressEscapes(t *testing.T) {
	k := planView(t, draftSteps, "dddippp", draftStatus)
	k.tt.Key(0, ui.KeyEscape)
	settle(k.tt)
	if k.app.panes.shown() == paneInspection {
		t.Errorf("escape leaves the view open: %q", k.tt.Texts())
	}
}

func TestProgressBarSegments(t *testing.T) {
	for _, tc := range []struct {
		width float32
		steps int
		want  bool
	}{{0, 20, true}, {400, 7, true}, {400, 20, true}, {196, 20, true}, {195, 20, false}, {600, 100, false}} {
		if got := segmented(tc.width, tc.steps); got != tc.want {
			t.Errorf("%d steps in %v: segmented %v", tc.steps, tc.width, got)
		}
	}
}

// longSteps is twenty steps with long texts, one of them a word that cannot
// break at a space.
func longSteps() []string {
	steps := []string{
		"Restore the draft, selected text and attachment order when returning to a conversation that already has an unfinished message",
		"Check apps/desktop/window/conversation_draft_restore_after_restart_with_many_attachments_test.go",
	}
	for i := len(steps); i < 20; i++ {
		steps = append(steps, draftSteps[i%len(draftSteps)]+", case "+strings.Repeat("I", i%3+1)+strings.Repeat(" again", i))
	}
	return steps
}

// At a narrow window every step is whole: inside the window, and under the one
// before it.
func TestExpandedProgressNarrow(t *testing.T) {
	const width = 480
	labels := longSteps()
	k := planView(t, labels, "ddibbpp"+strings.Repeat("p", 13), draftStatus)
	k.tt.Resize(width, snapHeight)
	settle(k.tt)
	var boxes []ui.Rect
	for _, text := range append([]string{"In progress", "completed", "Steps completed", draftStatus, "Up next", "Completed steps"}, labels...) {
		box := k.mustBox(text)
		if box.X < 0 || box.X+box.W > width || box.W <= 0 {
			t.Errorf("%q is cut: %v", text, box)
		}
		if text != "completed" {
			boxes = append(boxes, box)
		}
	}
	slices.SortFunc(boxes, func(a, b ui.Rect) int { return int(a.Y - b.Y) })
	for i := 1; i < len(boxes); i++ {
		if above := boxes[i-1]; above.Y+above.H > boxes[i].Y {
			t.Errorf("%v overlaps %v", above, boxes[i])
		}
	}
	if long, short := k.mustBox(labels[0]), k.mustBox(labels[2]); long.H <= short.H {
		t.Errorf("a long step does not wrap: %v, %v", long, short)
	}
}

func TestSnapshotExpandedProgress(t *testing.T) {
	size := image.Pt(snapWidth, snapHeight)
	long := longSteps()
	for _, tc := range []struct {
		name, marks, status string
		labels              []string
		size                image.Point
		stopped, folded     bool
	}{
		{name: "running", marks: "dddippp", status: draftStatus},
		{name: "blocked", marks: "ddddbpp", status: blockedWhy},
		{name: "blocked-beside", marks: "ddbippp", status: draftStatus},
		{name: "pending", marks: "ppppppp"},
		{name: "done", marks: "ddddddd", status: finishStatus},
		{name: "stopped", marks: "dddippp", status: draftStatus, stopped: true},
		{name: "folded", marks: "dddippp", status: draftStatus, folded: true},
		{name: "long", marks: "dddd" + "i" + strings.Repeat("p", 15), status: draftStatus, labels: long, size: image.Pt(snapWidth, 1400)},
		{name: "narrow", marks: "dddd" + "i" + strings.Repeat("p", 15), status: draftStatus, labels: long, size: image.Pt(480, 1600)},
		{name: "narrow-running", marks: "dddippp", status: draftStatus, size: image.Pt(480, snapHeight)},
		{name: "empty"},
	} {
		labels, at := draftSteps, size
		if tc.labels != nil {
			labels = tc.labels
		}
		if tc.size != (image.Point{}) {
			at = tc.size
		}
		k := planView(t, labels, tc.marks, tc.status)
		if tc.stopped {
			k.stops()
		}
		snapEach(t, "progress-"+tc.name, at, k.app.View, func(tt *ui.Tester) {
			if !tc.folded {
				return
			}
			settle(tt)
			if err := tt.Click("Completed steps"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
