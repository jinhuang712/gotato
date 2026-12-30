package window

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// unsent is a message that the Daemon refused or that the person took out of
// the queue, with why. session is the conversation it was for, and "" says a
// new one, which was not made. request is set for one that was sent and has no
// answer, by which the stream may show yet that it arrived.
type unsent struct {
	session, text, why string
	files              []contract.Attachment
	request            string
	persist            bool
	rescueID           string
	pendingPID         int
	updated            time.Time
}

// unsure reports whether the message may have arrived.
func (m *unsent) unsure() bool { return m.request != "" }

// unknownArrival begins what is said of a message that has no answer.
const (
	unknownArrival    = "It is not known whether "
	deletedDraftWhy   = "A conversation with an unsent draft was deleted."
	displacedDraftWhy = "Another window saved a different draft."
	keptFollowUpWhy   = "A follow-up draft was kept."
)

func isKeptDraftWhy(why string) bool {
	return why == deletedDraftWhy || why == displacedDraftWhy || why == keptFollowUpWhy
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

// keepUnsure keeps a message in a line of its own that may have arrived, until the
// stream shows that it did or the person takes it back.
// [DATA-LOSS] it does not go into the composer, where Enter would send it a second time.
func (a *App) keepUnsure(m unsent) {
	m.why = unknownArrival + "the message arrived."
	a.unsent.Update(func(all []unsent) []unsent { return append(slices.Clone(all), m) })
}

// keepUnsentOf keeps the messages of a conversation that is deleted among those
// of new ones.
//
// [DATA-LOSS] a message shows with its conversation, and nobody opens one that is gone.
func (a *App) keepUnsentOf(id string) {
	all := slices.Clone(a.unsent.Peek())
	for i := range all {
		if all[i].session == id {
			all[i].session = ""
		}
	}
	a.unsent.Set(all)
}

// takeUp puts a message that was not sent in the composer, files and all, over
// what the person typed since, and reports whether it did. It leaves the
// keyboard where it is, since a refusal may come while they type elsewhere.
// While they are in another conversation, edit an earlier message or compose a
// word with an input method it waits in a line of its own.
func (a *App) takeUp(m unsent) bool {
	if a.convs.selected.Peek() != m.session || a.draft.back.Peek().edits || a.draft.composing() {
		// [DATA-LOSS] the composer holds what the person types for another message, or a word that a change of the text would drop.
		a.unsent.Update(func(all []unsent) []unsent { return append(slices.Clone(all), m) })
		return false
	}
	a.draft.writePreservingCaret(a.handing.regain(m, a.draft.Peek()))
	return true
}

// textsApart is what stands between two texts of one draft.
const textsApart = "\n\n"

// over is a draft of text and, under it, what the person typed.
func over(text, typed string) string {
	if strings.TrimSpace(typed) == "" {
		return text
	}
	return text + textsApart + typed
}

// regain is a draft with a message that came back in it: under those that came
// back before it, and over what the person typed since.
func (h *handing) regain(m unsent, draft string) string {
	text := h.adopt(m.text, m.files)
	if typed, ok := strings.CutPrefix(draft, h.regained); ok && h.regained != "" && (typed == "" || strings.HasPrefix(typed, textsApart)) {
		text, draft = h.regained+textsApart+text, strings.TrimPrefix(typed, textsApart)
	}
	h.regained = text
	return over(text, draft)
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

// unsentText says how many messages were refused, and why when it is one, or that
// it is not known whether they arrived.
func (a *App) unsentText() string {
	here := a.unsentHere()
	if len(here) == 0 {
		return ""
	}
	// elsewhere says the messages were for new conversations, and another shows.
	elsewhere := here[0].session == "" && a.convs.selected.Get() != ""
	sure := slices.ContainsFunc(here, func(m unsent) bool { return !m.unsure() })
	unsure := slices.ContainsFunc(here, func(m unsent) bool { return m.unsure() })
	switch {
	case len(here) == 1 && isKeptDraftWhy(here[0].why):
		return here[0].why
	case len(here) == 1 && elsewhere && sure:
		return "The first message of a new conversation was not sent."
	case len(here) == 1:
		return cmp.Or(here[0].why, sentence(failedToSend))
	}
	if !slices.ContainsFunc(here, func(m unsent) bool { return m.why != deletedDraftWhy }) {
		return plural(len(here), "draft") + " from deleted conversations were kept."
	}
	if !slices.ContainsFunc(here, func(m unsent) bool { return !isKeptDraftWhy(m.why) }) {
		return plural(len(here), "unsent draft") + " were kept."
	}
	return severalUnsent(plural(len(here), "message"), sure, unsure, elsewhere)
}

// severalUnsent is unsentText for the messages that count names, some of which
// were surely not sent, or may have arrived.
func severalUnsent(count string, sure, unsure, elsewhere bool) string {
	switch {
	case unsure && !sure:
		return unknownArrival + "these " + count + " arrived."
	case unsure:
		return count + " were not sent, or may not have arrived."
	case elsewhere:
		return count + " of new conversations were not sent."
	}
	return count + " were not sent."
}

// givenBack builds the line for the messages that could not go back into the
// composer as they came.
func (a *App) givenBack() {
	ui.Show(func() bool { return len(a.unsentHere()) > 0 }, func() {
		a.lostLine("unsent", a.unsentText, a.restoreUnsent, func() { a.dismissUnsent() })
	})
}

// restoreUnsent puts the refused messages back into the composer, in the
// order they were sent, over what the person is typing.
func (a *App) restoreUnsent() {
	if a.draft.back.Peek().edits || a.draft.composing() {
		// [DATA-LOSS] Do not switch away or replace the composer while editing an earlier message or composing with an IME.
		return
	}
	here := ui.Untrack(a.unsentHere)
	if len(here) == 0 {
		a.draft.focus()
		return
	}
	if here[0].session != a.convs.selected.Peek() {
		// [DATA-LOSS] Switch first while rescued entries remain persisted on disk so an intermediate flush cannot drop them.
		a.startNew()
	}
	back := a.takeUnsentHere()
	for _, m := range back {
		a.takeUp(m)
	}
	if len(back) > 0 {
		// [DATA-LOSS] Flush once after restoring so rescued drafts move into the composer atomically on disk.
		a.drafts.flush(a.draft, &a.handing)
	}
	a.draft.focus()
}

// rescuedUnsent returns pending rescued drafts from deleted background
// conversations and detached in-flight new-conversation follow-ups so
// draftStore keeps them persisted until restored, assigned, or dismissed.
func (a *App) rescuedUnsent() []unsent {
	var out []unsent
	for _, m := range a.unsent.Peek() {
		if m.persist {
			out = append(out, m)
		}
	}
	for _, mk := range a.pendingMaking {
		if !mk.followUp.empty() {
			pid := os.Getpid()
			if mk.abandoned {
				pid = 0
			}
			out = append(out, unsent{
				text:       said(mk.followUp.whole()),
				files:      attachments(namedIn(mk.followUp.text, mk.followUp.files)),
				why:        deletedDraftWhy,
				persist:    true,
				rescueID:   mk.followUpID,
				pendingPID: pid,
				updated:    mk.followUp.updated,
			})
		}
	}
	return out
}

// syncRescuedUnsent updates live persisted rescue entries in a.unsent when the
// locked disk merge promoted a newer revision, preserved an equal-timestamp
// conflict, or suppressed a stale duplicate already dismissed by another build.
func (a *App) syncRescuedUnsent(updated []persistedDraft, dropped []string) {
	ids := rescuedIDSet(updated, dropped)
	if len(ids) == 0 {
		return
	}
	a.unsent.Update(func(all []unsent) []unsent { return replaceRescuedUnsent(all, ids, updated) })
}

func rescuedIDSet(items []persistedDraft, dropped []string) map[string]bool {
	ids := map[string]bool{}
	for _, pd := range items {
		if pd.ID != "" {
			ids[pd.ID] = true
		}
	}
	for _, id := range dropped {
		if id != "" {
			ids[id] = true
		}
	}
	return ids
}

func replaceRescuedUnsent(all []unsent, ids map[string]bool, updated []persistedDraft) []unsent {
	next := make([]unsent, 0, len(all)+len(updated))
	for _, m := range all {
		if m.persist && ids[m.rescueID] {
			continue
		}
		next = append(next, m)
	}
	for _, pd := range updated {
		if m, ok := unsentFromPersisted(pd); ok {
			next = append(next, m)
		}
	}
	return next
}

// dismissUnsent puts the refused messages that show away, and returns them.
func (a *App) dismissUnsent() []unsent {
	here := a.takeUnsentHere()
	if len(here) > 0 {
		a.drafts.flush(a.draft, &a.handing)
	}
	return here
}

func (a *App) takeUnsentHere() []unsent {
	here := ui.Untrack(a.unsentHere)
	if len(here) > 0 {
		for _, m := range here {
			a.handing.discardSentByRequest(m.request)
		}
		a.unsent.Set(slices.DeleteFunc(slices.Clone(a.unsent.Peek()), func(m unsent) bool { return m.session == here[0].session }))
	}
	return here
}
