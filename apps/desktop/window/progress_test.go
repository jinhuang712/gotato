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
	// Keep the step label unique to Progress when looking it up by text.
	k.app.prefs.change(func(p *Prefs) { p.SideSize = sideMinimal })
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

// headerTall is the height of the large progress over the composer with every
// step done: its first line and the room around it.
const headerTall = 2*cardBorder + 2*cardPadY + cardHead

// Over the composer the large progress folds to its header as its last step is
// done, while the Run still goes, and opens again with new steps. Only its height
// moves, as that of a card the person resizes does: both its sides stay where
// they are, and so does the size it was given.
func TestAFinishedProgressFoldsToItsHeader(t *testing.T) {
	const steps, all = 4, "All steps complete"
	for _, less := range []bool{false, true} {
		k := newTalk(t)
		k.tt.Resize(snapWidth, snapHeight)
		k.tt.SetReduceMotion(less)
		k.asks("A task")
		k.reports(steps, steps-1)
		kept := k.app.prefs.Peek().card(cardProgress)
		start := edgeOf(t, k.tt, "Progress card")
		if field := k.app.lift.fields[placeComposer].LayoutBounds(); start.X != field.X || start.W != field.W {
			t.Fatalf("the open card stands at %v in %v", start, field)
		}
		tall := func() (card, field float32) {
			t.Helper()
			box := edgeOf(t, k.tt, "Progress card")
			if box.X != start.X || box.W != start.W {
				t.Errorf("less motion %v: the card is %v wide at %v, want %v at %v", less, box.W, box.X, start.W, start.X)
			}
			return box.H, k.app.lift.fields[placeComposer].LayoutBounds().H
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
				t.Errorf("%s, less motion %v: the title stands %v under the top of the card midway, want %v", when, less, at, level())
			}
			if card, field = tall(); card != to || field != fieldTo {
				t.Errorf("%s, less motion %v: the card is %v high in %v, want %v in %v", when, less, card, field, to, fieldTo)
			}
		}
		goes("done", steps, open, headerTall, room, headerTall+overviewGap)
		if !k.app.convs.byID["s1"].run().Running {
			t.Fatal("the Run ended")
		}
		if !k.shows(all) || !k.shows("4 / 4") || k.names(progressTitle) || k.names("Step 4") {
			t.Errorf("the header says %q", k.tt.Texts())
		}
		title, count := boxOf(t, k.tt, all), boxOf(t, k.tt, "4 / 4")
		if left, right := title.X-start.X, start.X+start.W-(count.X+count.W); left != cardBorder+cardPadX+cardIconSlot || right != cardBorder+cardPadX {
			t.Errorf("the title stands %v from the left and the count %v from the right", left, right)
		}
		if got := k.app.prefs.Peek().card(cardProgress); got != kept {
			t.Errorf("the finished plan changed the card from %v to %v", kept, got)
		}
		goes("reopened", 1, headerTall, open, headerTall+overviewGap, room)
		if k.shows(all) || !k.names(progressTitle) || !k.names("Step 4") {
			t.Errorf("with steps to do the card says %q", k.tt.Texts())
		}
	}
}

// names reports whether a text on screen is label and no more, as in a card: the
// sidebar names a step after its number.
func (k *talk) names(label string) bool { return slices.Contains(k.tt.Texts(), label) }

// boxOf is where a text stands.
func boxOf(t *testing.T, tt *ui.Tester, text string) ui.Rect {
	t.Helper()
	box, ok := tt.Find(text)
	if !ok {
		t.Fatalf("no %q: %q", text, tt.Texts())
	}
	return box
}

// The header of a finished plan opens the whole progress from side to side, its
// grip included, and in the sidebar the card keeps its size and its steps.
func TestAFinishedProgressOpensAndStaysInTheSidebar(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth+overviewWidth, snapHeight)
	k.asks("A task")
	k.reports(3, 3)
	box := edgeOf(t, k.tt, "Progress card")
	const in = 3
	for _, at := range []ui.Point{
		{X: box.X + in, Y: box.Y + box.H/2}, {X: box.X + box.W/2, Y: box.Y + box.H - in},
		{X: box.X + box.W - in, Y: box.Y + in}, {X: box.X + box.W - cornerSize/2, Y: box.Y + box.H - cornerSize/2},
	} {
		k.tt.ClickAt(at)
		settle(k.tt)
		if !k.names("Step 3") || !k.shows("Collapse to card") {
			t.Errorf("a click at %v of %v opened %q", at, box, k.tt.Texts())
		}
		k.app.panes.close()
		settle(k.tt)
	}
	for size, says := range map[string]string{cardLarge: "Step 1", cardMedium: "Step 3"} {
		k.app.cards.setCard(CardPref{Name: cardProgress, Place: placeSidebar, Size: size})
		settle(k.tt)
		if !k.names(says) || k.shows("All steps complete") {
			t.Errorf("%s in the sidebar the card says %q", size, k.tt.Texts())
		}
	}
}

// A finished progress is one line only where the person made it small or the
// window is low, and its header still resizes to that line and back.
func TestAFinishedProgressIsSmallOnlyWhenAsked(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.asks("A task")
	k.reports(3, 3)
	is := func(when string, tall float32, size string) {
		t.Helper()
		k.rest()
		if box := edgeOf(t, k.tt, "Progress card"); box.H != tall || !k.shows("All steps complete") || !k.shows("3 / 3") {
			t.Errorf("%s: the card stands at %v, want it %v high: %q", when, box, tall, k.tt.Texts())
		}
		if got := k.app.prefs.Peek().card(cardProgress).Size; got != size {
			t.Errorf("%s: the card is kept %s, want %s", when, got, size)
		}
	}
	pull := func(by float32) {
		box := edgeOf(t, k.tt, "Progress card")
		grip := ui.Point{X: box.X + box.W - cornerSize/2, Y: box.Y + box.H - cornerSize/2}
		k.tt.Drag(grip, ui.Point{X: grip.X + by, Y: grip.Y + by})
	}
	is("done", headerTall, cardLarge)
	k.tt.Resize(snapWidth, roomLow-1)
	is("in a low window", controlHeight, cardLarge)
	k.tt.Resize(snapWidth, snapHeight)
	is("with room again", headerTall, cardLarge)
	pull(-cornerSize)
	is("pulled in", controlHeight, cardSmall)
	pull(cornerSize)
	is("pulled out", headerTall, cardLarge)
}

// The card under a finished progress moves up with its lower edge, and keeps its
// size and its left side.
func TestAFinishedProgressMovesTheCardUnderIt(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.asks("A task")
	k.app.cards.setCard(CardPref{Name: cardContext, Place: placeComposer, Size: cardSmall})
	k.reports(4, 3)
	was := edgeOf(t, k.tt, "Context card")
	for _, done := range []int{4, 1} {
		k.reports(4, done)
		over, under := edgeOf(t, k.tt, "Progress card"), edgeOf(t, k.tt, "Context card")
		if under.Y != over.Y+over.H+overviewGap || under.X != was.X || under.W != was.W || under.H != was.H {
			t.Errorf("with %d done the Context stands at %v under %v, and stood at %v", done, under, over, was)
		}
	}
}

// A finished plan leaves its room to the other cards over the composer, which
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

// However long the plan is, the count at the end of a medium card's title ends
// where its lines do.
func TestTheCountOfAPlanIsNeverCut(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.asks("A long task")
	k.app.room.overviewShown.Set(true)
	k.app.cards.setCard(CardPref{Name: cardProgress, Place: placeSidebar, Size: cardMedium})
	for _, all := range []int{3, 12, 13, 40, 120} {
		k.reports(all, all-1)
		settle(k.tt)
		card, count := boxOf(t, k.tt, progressTitle+" card"), boxOf(t, k.tt, outOf{all - 1, all}.spaced())
		if end, want := count.X+count.W, card.X+card.W-cardBorder-cardPadX; end < want-lineSlack || end > want+lineSlack/2 {
			t.Errorf("the count of %d steps ends at %v, want %v", all, end, want)
		}
	}
}
