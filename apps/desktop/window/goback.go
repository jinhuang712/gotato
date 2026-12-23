package window

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/models"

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
	a.focusComposer()
	if back := a.back.Peek(); back.key == it.ID && back.edits {
		return
	}
	a.stayHere()
	a.back.Set(goingBack{key: it.ID, before: it.Message, edits: true, kept: a.draft.Peek()})
	a.write(a.handing.adopt(it.Text, it.Files))
}

// rewindTo picks an earlier message as the point to go back to: the next
// message takes its place, and the composer stays as it is.
func (a *App) rewindTo(it *timeline.Item) {
	a.focusComposer()
	a.stayHere()
	a.back.Set(goingBack{key: it.ID, before: it.Message})
}

// stayHere takes the pick back, and gives the composer what it held.
func (a *App) stayHere() {
	back := a.back.Peek()
	a.back.Set(goingBack{})
	if back.edits {
		a.write(back.kept)
	}
}

// write puts text in the composer in place of what it holds, with the caret
// at its end.
func (a *App) write(text string) {
	if a.composer == nil {
		a.draft.Set(text)
		return
	}
	// The draft may be ahead of the composer while a key is handled, so the
	// end is past any text and not the draft's.
	a.composer.ReplaceText(0, math.MaxInt, text)
}

// goesBack says the next message takes the place of an earlier one. A
// binding that calls it follows the pick.
func (a *App) goesBack() bool { return a.back.Get().key != "" }

// promptBack sends p in place of the earlier message picked. A refused one
// goes back into the composer with the pick, unless the person went on. It
// runs off the UI thread.
func (a *App) promptBack(cv *conversation, p contract.Prompt, back goingBack) {
	p.Before = string(back.before)
	err := a.daemon.Prompt(a.daemon.ctx, cv.id, p)
	a.daemon.post(func() {
		if err != nil && a.convs.selected.Peek() == cv.id && !ui.Untrack(a.goesBack) && a.draft.Peek() == back.kept && !a.composing() {
			cv.problem.Set(a.refused(cv, p.Text, err))
			a.write(a.handing.adopt(p.Text, p.Attachments))
			a.back.Set(back)
			return
		}
		a.sent(cv.id, p.Text, p.Attachments, err)
	})
}

// backLine builds the line at the top of the composer that says the next
// message takes the place of an earlier one, with the way out of it.
func (a *App) backLine() {
	ui.Row().Key("going-back").Style(s.Padding(0, 0, 0, padControl), s.Gap(gapLoose)).Children(func() {
		ui.Text(func() string {
			if a.back.Get().edits {
				return "Editing an earlier message"
			}
			return "Rewinding to an earlier message"
		}).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		a.textButton("stay-here", "Cancel", nil, nil).Style(s.FontSize(sizeCaption)).OnClick(func() {
			a.stayHere()
			a.focusComposer()
		})
	})
}
