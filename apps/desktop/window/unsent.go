package window

import (
	"cmp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// unsent is a message that the Daemon refused or that the person took out of
// the queue, with why. session is the conversation it was for, and "" says a
// new one, which was not made.
type unsent struct {
	session, text, why string
	files              []contract.Attachment
}

// giveBack gives a refused message back to the person, with the reason over
// the composer that takes it up.
func (a *App) giveBack(m unsent) {
	if !a.takeUp(m) {
		return
	}
	problem := a.problem
	if cv := a.convs.byID[m.session]; cv != nil {
		problem = cv.problem
	}
	problem.Set(m.why)
}

// takeUp puts a message that was not sent in the composer, files and all, over
// what the person typed since, and reports whether it did. While they are in
// another conversation or edit an earlier message it waits in a line of its own.
func (a *App) takeUp(m unsent) bool {
	if a.convs.selected.Peek() != m.session || a.back.Peek().edits {
		// [DATA-LOSS] the composer holds what the person types for another message.
		a.unsent.Update(func(all []unsent) []unsent { return append(slices.Clone(all), m) })
		return false
	}
	a.write(over(a.handing.adopt(m.text, m.files), a.draft.Peek()))
	a.focusComposer()
	return true
}

// over is a draft of text and, under it, what the person typed.
func over(text, typed string) string {
	if strings.TrimSpace(typed) == "" {
		return text
	}
	return text + "\n\n" + typed
}

// unsentHere is the refused messages that the window shows: those of the open
// conversation, or else those of new ones, which have no other place. A
// binding that calls it follows both.
func (a *App) unsentHere() []unsent {
	all, open := a.unsent.Get(), a.convs.selected.Get()
	of := func(session string) []unsent {
		return slices.DeleteFunc(slices.Clone(all), func(m unsent) bool { return m.session != session })
	}
	if here := of(open); len(here) > 0 {
		return here
	}
	return of("")
}

// unsentText says how many messages were refused, and why when it is one.
func (a *App) unsentText() string {
	here := a.unsentHere()
	switch {
	case len(here) == 0:
		return ""
	case len(here) > 1 && here[0].session == "" && a.convs.selected.Get() != "":
		return plural(len(here), "message") + " of new conversations were not sent."
	case len(here) > 1:
		return plural(len(here), "message") + " were not sent."
	case here[0].session == "" && a.convs.selected.Get() != "":
		return "The first message of a new conversation was not sent."
	}
	return cmp.Or(here[0].why, sentence(failedToSend))
}

// givenBack builds the line for the messages that could not go back into the
// composer as they came.
func (a *App) givenBack() {
	ui.Show(func() bool { return len(a.unsentHere()) > 0 }, func() {
		a.lostLine("unsent", a.unsentText, func() bool { return true }, a.restoreUnsent, func() { a.dismissUnsent() })
	})
}

// restoreUnsent puts the refused messages back into the composer, in the
// order they were sent, over what the person is typing.
func (a *App) restoreUnsent() {
	back := a.dismissUnsent()
	if len(back) > 0 && back[0].session != a.convs.selected.Peek() {
		a.startNew()
	}
	for _, m := range slices.Backward(back) {
		a.takeUp(m)
	}
}

// dismissUnsent puts the refused messages that show away, and returns them.
func (a *App) dismissUnsent() []unsent {
	here := ui.Untrack(a.unsentHere)
	if len(here) > 0 {
		a.unsent.Set(slices.DeleteFunc(slices.Clone(a.unsent.Peek()), func(m unsent) bool { return m.session == here[0].session }))
	}
	return here
}
