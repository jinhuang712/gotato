package window

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// worksOn has the Agent report one step, which is under way.
func (k *talk) worksOn(label string) {
	k.updates(contract.SessionUpdate{Title: "A task", Steps: []contract.Step{{Label: label, State: contract.StepInProgress}}})
}

// reports has the Agent report n steps, with done of them done and the next
// one under way.
func (k *talk) reports(n, done int) { k.updates(stepsDone(n, done)) }

// stepsDone is n steps, with done of them done and the next one under way.
func stepsDone(n, done int) contract.SessionUpdate {
	update := contract.SessionUpdate{Title: "A task"}
	for i := range n {
		state := contract.StepPending
		switch {
		case i < done:
			state = contract.StepDone
		case i == done:
			state = contract.StepInProgress
		}
		update.Steps = append(update.Steps, contract.Step{Label: fmt.Sprint("Step ", i+1), State: state})
	}
	return update
}

// updates has the Agent make one call of update_session.
func (k *talk) updates(update contract.SessionUpdate) {
	k.tells(update)
	k.rest()
}

// tells makes that call, and leaves what it moves on its way.
func (k *talk) tells(update contract.SessionUpdate) {
	k.calls++
	id := models.ToolCallID(fmt.Sprint("call-", k.calls))
	c := call(k.t, string(id), contract.ToolUpdateSession, update)
	k.feed(core.ReplyEnded{Header: k.head(), Message: models.Message{ID: models.MessageID("r-" + id), Role: models.RoleAssistant, ToolCalls: []models.ToolCall{c}}})
	k.feed(core.ToolStarted{Header: k.head(), CallID: id})
	result := models.ToolResult{CallID: id, Status: models.ToolResultStatusOK}
	k.feed(core.ToolResultCommitted{Header: k.head(), CallID: id, Status: result.Status, Message: models.Message{Role: models.RoleToolResult, ToolResult: &result}})
}

// A long list of steps takes no more room than a short one, and the step
// under way stands in its middle as the Agent goes on.
func TestALongProgressScrolls(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.asks("A long task")
	height := func() float32 { return k.app.convs.byID["s1"].view.list.LayoutBounds().H }
	k.reports(3, 0)
	short := height()
	k.reports(stepsShown, 0)
	full := height()
	if short-full != 3*stepRow {
		t.Errorf("%d steps take %v more than 3, want %v", stepsShown, short-full, 3*stepRow)
	}
	first := place(t, k.tt, "Step 1")
	k.reports(20, 0)
	if height() != full || place(t, k.tt, "Step 1") != first {
		t.Errorf("20 steps leave the conversation %v and not %v", height(), full)
	}
	middle := first + (stepsShown-1)*stepRow/2
	for _, done := range []int{9, 10, 5} {
		k.reports(20, done)
		if y := place(t, k.tt, fmt.Sprint("Step ", done+1)); y != middle {
			t.Errorf("with %d done the next step is at %v, want %v", done, y, middle)
		}
	}
	k.reports(20, 19)
	if y := place(t, k.tt, "Step 20"); y != first+(stepsShown-1)*stepRow {
		t.Errorf("with the last step under way it is at %v", y)
	}
}

// Over the composer the progress folds to one line as its last step is done,
// while the Run still goes, and opens again with new steps. It moves there as a
// card that the person resizes does, and keeps the size they gave it.
func TestAFinishedProgressFoldsToOneLine(t *testing.T) {
	const steps, all = 4, "All steps complete"
	for _, less := range []bool{false, true} {
		k := newTalk(t)
		k.tt.Resize(snapWidth, snapHeight)
		k.tt.SetReduceMotion(less)
		k.asks("A task")
		k.reports(steps, steps-1)
		kept := k.app.prefs.Peek().card(cardProgress)
		tall := func() (card, field float32) {
			return edgeOf(t, k.tt, "Progress card").H, k.app.lift.fields[placeComposer].LayoutBounds().H
		}
		open, room := tall()
		// goes checks that a report takes the card and its place from one height
		// to another, through those between unless there is to be less motion.
		goes := func(when string, done int, from, to, fieldFrom, fieldTo float32) {
			t.Helper()
			k.tells(stepsDone(steps, done))
			k.tt.Advance(midway)
			card, field := tall()
			between := func(at, x, y float32) bool { return at > min(x, y)+1 && at < max(x, y)-1 }
			if less && (card != to || field != fieldTo) || !less && (!between(card, from, to) || !between(field, fieldFrom, fieldTo)) {
				t.Errorf("%s, less motion %v: midway the card is %v high in %v, between %v in %v and %v in %v", when, less, card, field, from, fieldFrom, to, fieldTo)
			}
			level := func() float32 { return place(t, k.tt, all) - edgeOf(t, k.tt, "Progress card").Y }
			at := float32(0)
			if done == steps {
				at = level()
			}
			k.rest()
			if done == steps && (at-level() > 1 || level()-at > 1) {
				t.Errorf("%s, less motion %v: the line stands %v under the top of the card midway, want %v", when, less, at, level())
			}
			if card, field = tall(); card != to || field != fieldTo {
				t.Errorf("%s, less motion %v: the card is %v high in %v, want %v in %v", when, less, card, field, to, fieldTo)
			}
		}
		line := float32(controlHeight)
		goes("done", steps, open, line, room, line+overviewGap)
		if !k.app.convs.byID["s1"].run().Running {
			t.Fatal("the Run ended")
		}
		if !k.shows(all) || !k.shows("4 / 4") || k.names("Step 4") {
			t.Errorf("the line says %q", k.tt.Texts())
		}
		if got := k.app.prefs.Peek().card(cardProgress); got != kept {
			t.Errorf("the finished plan changed the card from %v to %v", kept, got)
		}
		goes("reopened", 1, line, open, line+overviewGap, room)
		if k.shows(all) || !k.names("Step 4") {
			t.Errorf("with steps to do the card says %q", k.tt.Texts())
		}
	}
}

// names reports whether a text on screen is label and no more, as in a card: the
// sidebar names a step after its number.
func (k *talk) names(label string) bool { return slices.Contains(k.tt.Texts(), label) }

// The line of a finished plan opens the whole progress, and in the sidebar the
// card keeps its size and its steps.
func TestAFinishedProgressOpensAndStaysInTheSidebar(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth+overviewWidth, snapHeight)
	k.asks("A task")
	k.reports(3, 3)
	box := edgeOf(t, k.tt, "Progress card")
	k.tt.ClickAt(ui.Point{X: box.X + box.W - cornerSize/2, Y: box.Y + box.H/2})
	settle(k.tt)
	if !k.names("Step 3") || !k.shows("Collapse to card") {
		t.Errorf("the line opened %q", k.tt.Texts())
	}
	k.app.panes.close()
	for size, says := range map[string]string{cardLarge: "Step 1", cardMedium: "Step 3"} {
		k.app.cards.setCard(CardPref{Name: cardProgress, Place: placeSidebar, Size: size})
		settle(k.tt)
		if !k.names(says) || k.shows("All steps complete") {
			t.Errorf("%s in the sidebar the card says %q", size, k.tt.Texts())
		}
	}
}

// A finished plan takes no room from the other cards over the composer, which
// open as it folds and give way again with new steps.
func TestAFinishedProgressLeavesItsRoom(t *testing.T) {
	k := newTalk(t)
	k.asks("A task")
	k.reports(stepsShown, 1)
	for _, name := range []string{cardContext, cardProgress} {
		k.app.cards.setCard(CardPref{Name: name, Place: placeComposer, Size: cardLarge})
	}
	k.tt.Resize(snapWidth, roomLow)
	k.rest()
	for _, done := range []int{1, stepsShown, 2} {
		k.reports(stepsShown, done)
		if got, want := k.app.cards.isSqueezed(cardContext), done < stepsShown; got != want {
			t.Errorf("with %d of %d done the Context gives way: %v, want %v", done, stepsShown, got, want)
		}
	}
}
