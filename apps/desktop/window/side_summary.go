package window

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// stateTally counts the conversations of a group by the state of their
// cards. A folded group says it on its one line, so that folding hides
// nothing that asks for the person.
type stateTally [cardFailed + 1]int

// tallyOf counts the states of the Sessions' cards.
func (l listing) tallyOf(rows []contract.SessionInfo) stateTally {
	var t stateTally
	for _, s := range rows {
		t[stateOf(s, l.seen, l.now)]++
	}
	return t
}

// summaryOrder is the order the eye meets the states in on a folded group's
// line: what went wrong, then what is finished, then what still goes.
var summaryOrder = [...]cardState{cardFailed, cardDone, cardRunning}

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
	for _, state := range summaryOrder {
		if t[state] > 0 {
			runs = append(runs, summaryRun{state, t[state]})
		}
	}
	if len(runs) == 0 && t[cardIdle] > 0 {
		runs = append(runs, summaryRun{cardIdle, t[cardIdle]})
	}
	return runs
}

// tallyWords are the states of a tally in words, for the tooltip and for a
// person who does not see the marks.
var tallyWords = map[cardState]string{cardFailed: "failed", cardDone: "done", cardRunning: "running", cardIdle: "idle"}

// words says every state of the group, idle included: "1 failed, 2 running,
// 5 idle".
func (t stateTally) words() string {
	var parts []string
	for _, state := range append(summaryOrder[:], cardIdle) {
		if t[state] > 0 {
			parts = append(parts, strconv.Itoa(t[state])+" "+tallyWords[state])
		}
	}
	return strings.Join(parts, ", ")
}

// total is how many conversations the tally counts.
func (t stateTally) total() int {
	n := 0
	for _, c := range t {
		n += c
	}
	return n
}

// The room between two marks of one state on a folded group's line, in points.
const markGap = 3

// foldedEnd builds the end of a folded header: the states of its
// conversations as their cards' own marks, and the number of the idle ones
// when nothing else goes on.
func (b *sidebar) foldedEnd(it sideItem) {
	ui.Row().Style(style.NoShrink(true), style.Gap(headGap), style.Align(style.Center)).Label(it.tally.words()).Children(func() {
		for _, run := range it.tally.runs() {
			ui.Row().Key(int(run.state)).Style(style.Gap(markGap), style.Align(style.Center)).Children(func() {
				for i := range run.marks() {
					ui.Box().Key(i).Children(func() { b.a.stateMark(run.state) })
				}
				if run.state == cardIdle || run.counted() {
					ui.Text(strconv.Itoa(run.count)).Style(style.FontSize(sizeCaption), style.SingleLine(true), style.FontFeatures("tnum"),
						style.TextColor(b.a.stateInk(run.state)))
				}
			})
		}
	})
}

// stateSince is when a Session's card last changed what it says: when its
// last Run ended, else when the conversation last changed.
func stateSince(s contract.SessionInfo) time.Time {
	if !s.Running && s.Last != nil && !s.Last.EndedAt.IsZero() {
		return s.Last.EndedAt
	}
	return s.UpdatedAt
}
