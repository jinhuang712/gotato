package window

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// NewConversation opens an empty conversation. It is what the menu's New
// Conversation does.
func (a *App) NewConversation() {
	a.showWindow()
	a.startNew()
}

// OpenSession brings the Session requested by the CLI into view, even if
// the window was inspecting Context. Call it on the UI thread.
func (a *App) OpenSession(id string) {
	a.showWindow()
	// What went wrong before the window opened is not read yet.
	problem := a.problem.Peek()
	a.open(id)
	a.problem.Set(problem)
}

// open shows the conversation of a Session and follows it.
func (a *App) open(id string) {
	a.panes.close()
	a.draft.focus()
	a.choose(id)
}

// choose makes a conversation the one the window shows, under Settings or
// whatever else is in its place, and follows it.
func (a *App) choose(id string) { a.enter(id) }

// enter is choose for a conversation that the person came to through doors.
func (a *App) enter(id string, doors ...agentDoor) {
	a.problem.Set("")
	a.picker.forget()
	a.drafts.switchTo(id, a.draft, &a.handing)
	a.convs.followNow(id)
	a.convs.show(id, doors...)
}

// standpoint is where the person stands in the window: what shows under the
// header, and the conversation, or which of the new ones.
type standpoint struct {
	pane         paneKind
	conversation string
	started      int
}

// stands is where the person stands now. An answer moves only a person who
// still stands where they asked.
func (a *App) stands() standpoint {
	return standpoint{ui.Untrack(a.panes.shown), a.convs.selected.Peek(), a.started.Peek()}
}

// startNew opens an empty conversation: its Session is created with its
// first message.
func (a *App) startNew() {
	// [IMPORTANT] the conversation is let go before the pane over it closes: were it to show for a moment, followSeen would keep a result nobody saw as looked at.
	a.letGoOpen()
	a.panes.close()
	a.draft.focus()
}

// letGoOpen puts an empty conversation in the place of the open one, under
// Settings or whatever else the person looks at, and leaves the keyboard alone.
func (a *App) letGoOpen() {
	bump(a.started)
	a.detachMakingFollowUp()
	a.problem.Set("")
	a.drafts.switchTo("", a.draft, &a.handing)
	a.convs.show("")
	a.picker.forget()
}

// detachMakingFollowUp preserves any follow-up typed for an in-flight new
// Session (whether still active in "" or stored when switching to another
// conversation) onto the pending creation and persists it until NewSession finishes.
func (a *App) detachMakingFollowUp() {
	making := a.making
	if making == nil {
		return
	}
	a.making = nil
	making.detached = true
	if making.followUpID == "" {
		making.followUpID = a.nextPendingID()
	}
	if a.convs.selected.Peek() == "" {
		cur := a.drafts.snapshot(a.draft, &a.handing)
		if cur.empty() {
			return
		}
		making.followUp = cur
		a.pendingMaking = append(a.pendingMaking, making)
		a.drafts.drop("", a.draft, &a.handing)
		return
	}
	taken, ok := a.drafts.take("")
	if !ok || taken.empty() {
		return
	}
	making.followUp = taken
	a.pendingMaking = append(a.pendingMaking, making)
	a.drafts.flush(a.draft, &a.handing)
}

// askAgent opens a new conversation whose composer asks the Agent for what
// text says, over what the new conversation already holds while keeping other
// conversations' drafts isolated.
func (a *App) askAgent(text string) {
	a.startNew()
	a.draft.stayHere()
	typed := a.draft.Peek()
	// A second press finds the text of the first.
	if !strings.HasPrefix(typed, text) {
		a.draft.write(over(text, typed))
	}
}

// remove deletes a conversation that has no Run in flight, and closes it
// when it is the open one. A person who opened something else meanwhile stays
// there, unless that is a card of the conversation, which goes with it.
func (a *App) remove(id string) {
	asked := a.stands()
	a.deleting[id] = true
	a.convs.sessions.change(change[[]contract.SessionInfo]{key: id, send: func(daemon Backend, ctx context.Context) error {
		return daemon.Delete(ctx, id)
	}}, func(err error) {
		delete(a.deleting, id)
		if err != nil {
			a.problem.Set(problemOf("The conversation could not be deleted", err))
			return
		}
		a.drafts.markDeletedSession(id)
		a.drafts.drop(id, a.draft, &a.handing)
		if !a.forget(id) {
			return
		}
		if a.stands() == asked {
			a.startNew()
			return
		}
		a.leaveDeleted()
	})
}

// rescueDeletedDraft moves an unsent draft from a background conversation
// deleted elsewhere into the Restore draft queue and persists it until the
// person restores or dismisses it. When no local draft exists, it still marks
// the session deleted so any peer-only draft on disk is rescued rather than
// stranded under an inaccessible session ID.
func (a *App) rescueDeletedDraft(id string) {
	if !a.stageDeletedDraft(id) {
		a.drafts.markDeletedSession(id)
	}
	a.drafts.flush(a.draft, &a.handing)
}

func (a *App) stageDeletedDraft(id string) bool {
	entry, ok := a.drafts.take(id)
	if !ok || strings.TrimSpace(entry.whole()) == "" {
		return false
	}
	// [DATA-LOSS] Preserve an unsent draft from a conversation deleted by another Client.
	a.unsent.Update(func(all []unsent) []unsent {
		return append(slices.Clone(all), unsent{
			text:     said(entry.whole()),
			files:    attachments(namedIn(entry.text, entry.files)),
			why:      deletedDraftWhy,
			persist:  true,
			rescueID: "deleted:" + id,
			updated:  entry.updated,
		})
	})
	return true
}

// sessionListCap matches Client.Sessions' pagination bound (10 pages × 500).
// When list reaches this bound, a vanished item may have aged past the last
// page rather than being deleted, so speculative list-diff rescue is skipped.
const sessionListCap = 5000

// rescueMissingDrafts rescues saved drafts belonging to idle conversations that
// were present in the previous session list and vanished from the new one,
// reconciling confirmed deletions against disk even when only another build
// wrote a draft for the deleted session.
func (a *App) rescueMissingDrafts(list, prev []contract.SessionInfo) {
	if list == nil || prev == nil || a.drafts == nil || len(list) >= sessionListCap {
		return
	}
	present := make(map[string]bool, len(list))
	for _, s := range list {
		present[s.ID] = true
	}
	vanished := false
	for _, s := range prev {
		if present[s.ID] || s.ID == a.drafts.active || a.deleting[s.ID] {
			continue
		}
		vanished = true
		a.keepUnsentOf(s.ID)
		if !a.stageDeletedDraft(s.ID) {
			a.drafts.markDeletedSession(s.ID)
		}
	}
	if vanished {
		a.drafts.flush(a.draft, &a.handing)
	}
}

// reconcileUnsentSessions detaches persisted refused prompts whose session no
// longer exists in a confirmed full Daemon listing (below the 5,000 cap). It
// runs only on Backend.Sessions responses, never on optimistic convs.add lists.
func (a *App) reconcileUnsentSessions(list []contract.SessionInfo) {
	if list == nil || a.drafts == nil || len(list) >= sessionListCap {
		return
	}
	present := make(map[string]bool, len(list))
	for _, s := range list {
		present[s.ID] = true
	}
	next := slices.Clone(a.unsent.Peek())
	changed := false
	for i := range next {
		// The list leaves out the sub-agents, which the window knows from their conversation.
		if id := next[i].session; id != "" && !present[id] && !a.convs.isAgent(id) {
			next[i].session = ""
			changed = true
		}
	}
	if changed {
		a.unsent.Set(next)
		a.drafts.flush(a.draft, &a.handing)
	}
}

// deletedElsewhere lets go of a conversation that another Client deleted, as
// remove does, and says so when the person is in it. What they typed there
// stays in the composer; a background conversation's unsent draft is offered
// via Restore draft rather than dropped silently.
func (a *App) deletedElsewhere(id string) {
	ownDelete := a.deleting[id]
	if !a.forget(id) {
		if ownDelete {
			a.drafts.markDeletedSession(id)
			a.drafts.drop(id, a.draft, &a.handing)
			return
		}
		a.rescueDeletedDraft(id)
		return
	}
	if ownDelete {
		a.drafts.markDeletedSession(id)
		a.drafts.drop(id, a.draft, &a.handing)
		a.leaveDeleted()
		return
	}
	if a.draft.back.Peek().edits {
		// [DATA-LOSS] an earlier message that is being changed is taken out of the composer with its conversation.
		changed := a.draft.Peek()
		a.draft.stayHere()
		a.draft.write(over(changed, a.draft.Peek()))
	} else {
		a.draft.stayHere()
	}
	// Detach any pending new-conversation creation before reusing "" for the
	// deleted conversation's composer text so its draft never contaminates the new Session.
	a.detachMakingFollowUp()
	// [DATA-LOSS] Preserve what the person was typing in the deleted conversation onto the new conversation composer.
	a.drafts.promotePreserve("", a.draft, &a.handing)
	a.leaveDeleted()
	a.problem.Set(lineDeleted)
}

// lineDeleted is the line over the composer once the conversation that was open
// is gone.
const lineDeleted = "The conversation was deleted."

// forget drops what the window holds of a conversation that is deleted, and
// reports whether it is the open one, which the caller leaves.
func (a *App) forget(id string) (open bool) {
	if cv := a.convs.byID[id]; cv != nil {
		cv.stop()
		delete(a.convs.byID, id)
	}
	a.unpin(id)
	a.keepUnsentOf(id)
	a.handing.discardSession(id)
	return a.convs.selected.Peek() == id
}

// leaveDeleted leaves the open conversation, which is deleted, for an empty
// one. The person stays in what covers it, unless that is a card of the
// conversation, which goes with it.
func (a *App) leaveDeleted() {
	if a.stands().pane == paneInspection {
		a.startNew()
		return
	}
	a.letGoOpen()
}
