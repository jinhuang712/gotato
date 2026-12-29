package window

import (
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// goingBack is the earlier message the next one takes the place of. The
// conversation goes back only as that next message is sent, so a pick is
// taken back at no cost. The zero value is no pick.
type goingBack struct {
	// key is the message's row in the stream, and before the message.
	key    string
	before models.MessageID
	// edits says the composer holds the message's text to change, and kept
	// what it held until then.
	edits bool
	kept  string
}

// alphaLeft is how strongly the part of a conversation shows that the next
// message leaves behind.
const alphaLeft = 0.32

// editMessage puts an earlier message in the composer, to be changed and
// sent in its own place.
func (a *App) editMessage(it *timeline.Item) {
	a.draft.edit(it, func() string { return a.handing.adopt(it.Text, it.Files) })
}

// promptBack sends p in place of the earlier message picked. A refused one
// goes back into the composer with the pick, unless the person went on. It
// runs off the UI thread.
func (a *App) promptBack(backend Backend, cv *conversation, p contract.Prompt, back goingBack) {
	p.Before = string(back.before)
	err := backend.Prompt(a.daemon.ctx, cv.id, p)
	a.daemon.post(func() {
		if client.NotRun(err) && a.convs.selected.Peek() == cv.id && !ui.Untrack(a.draft.goesBack) && a.draft.Peek() == back.kept && !a.draft.composing() {
			a.convs.sends.answered(p.RequestID)
			cv.problem.Set(a.refused(cv, p.RequestID, err))
			a.draft.pickAgain(back, a.handing.adopt(p.Text, p.Attachments))
			return
		}
		a.sent(cv.id, p, err)
	})
}
