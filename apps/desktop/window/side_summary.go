package window

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// stateTally counts the conversations of a group by the state of their
// cards. A folded group says it on its one line, so that folding hides
// nothing that asks for the person.
type stateTally [cardStates]int

// tallyOf counts the states of the Sessions' cards.
func (l listing) tallyOf(rows []contract.SessionInfo) stateTally {
	var t stateTally
	for _, s := range rows {
		t[stateOf(s, l.prefs, l.now)]++
	}
	return t
}

// markLimit is how many conversations in one state get a mark each on a
// folded group's line. The eye takes in about four things without counting,
// and three stays well inside that. More are one mark and their number.
const markLimit = 3

// summaryRun is one state's part of a folded group's line.
type summaryRun struct {
	state cardState
	count int
}

// counted reports whether the number stands beside one mark, in place of a
// mark for each conversation.
func (r summaryRun) counted() bool { return r.count > markLimit }

// marks is how many marks the run draws. An idle conversation has no mark,
// so idle ones are a number alone.
func (r summaryRun) marks() int {
	switch {
	case r.state == cardIdle:
		return 0
	case r.counted():
		return 1
	}
	return r.count
}

// runs is what the line of a folded group draws: the states that say
// something, most urgent first. Idle conversations show only when nothing
// else goes on, so a quiet group still says how many it holds.
func (t stateTally) runs() []summaryRun {
	var runs []summaryRun
	for i, count := range slices.Backward(t[:]) {
		if state := cardState(i); count > 0 && state != cardIdle {
			runs = append(runs, summaryRun{state, count})
		}
	}
	if len(runs) == 0 && t[cardIdle] > 0 {
		runs = append(runs, summaryRun{cardIdle, t[cardIdle]})
	}
	return runs
}

// words says every state of the group, idle included, for the tooltip and for a
// person who does not see the marks: "1 failed, 2 running, 5 idle".
func (t stateTally) words() string {
	var states []tally
	for state, count := range slices.Backward(t[:]) {
		if count > 0 {
			states = append(states, cardSigns[state].tally(count))
		}
	}
	return wordsOf(states)
}

// markGap is the room between two marks of one state on a folded group's line,
// in points.
const markGap = 3

// countInk is the ink of the number of a run: that of the mark beside it, and
// that of the group's name for idle conversations, which have no mark.
func (r summaryRun) countInk() style.Color {
	if r.state == cardIdle {
		return colors.text2
	}
	return cardSigns[r.state].ink
}

// foldedEnd builds the end of a folded header: the states of its
// conversations as their cards' own marks, and the number of the idle ones
// when nothing else goes on. The header of an open group has none.
func foldedEnd(it sideItem) {
	if !it.folded {
		return
	}
	ui.Row().Style(style.NoShrink(true), style.Gap(headGap), style.Align(style.Center)).Label(it.tally.words()).Children(func() {
		for _, run := range it.tally.runs() {
			run.draw()
		}
	})
}

// draw shows one state's marks and optional count.
func (run summaryRun) draw() {
	ui.Row().Key(int(run.state)).Style(style.Gap(markGap), style.Align(style.Center)).Children(func() {
		for i := range run.marks() {
			ui.Box().Key(i).Children(func() { stateMark(run.state) })
		}
		if run.state == cardIdle || run.counted() {
			ui.Text(grouped(run.count)).Style(style.FontSize(sizeCaption), style.SingleLine(true), style.FontFeatures("tnum"),
				style.TextColor(run.countInk()))
		}
	})
}
