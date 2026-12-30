package window

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// The sizes of the block of the messages that wait, in points.
const (
	// queueTrim is how much less its first line and the room under its last
	// one take than those of the other blocks of the dock.
	queueTrim = 6
	// queueApart is the room between the text of a message and its end.
	queueApart = gapLoose + 2
	// queueMaxRows caps visible queued messages before the queue scrolls.
	queueMaxRows = 5
	// queueThumbs is the most pictures of a message that show, and the others
	// are counted. A picture is queueThumbWidth by queueThumbHeight.
	queueThumbs      = 3
	queueThumbWidth  = 74
	queueThumbHeight = 42
	queueThumbRadius = 6
	// queueWordsLeast is the room that the pictures of a message leave its words
	// in a narrow column, and queueNoteYields the share of the note at its end in
	// what the line lacks, so that the note is cut before the message.
	queueWordsLeast = 40
	queueNoteYields = 100
)

// queued is the messages that wait for the Run of the open conversation. A
// binding that calls it follows the conversation's Events.
func (c *conversations) queued() []timeline.Queued {
	if cv := c.current(); cv != nil {
		return cv.state().Queue()
	}
	return nil
}

// queueBlock builds the messages that wait for the Run: one line each, cut to
// one line of text, under a heading directly over the composer. They start where
// the text of the message being typed does.
func (a *App) queueBlock() {
	ui.Show(func() bool { return len(a.convs.queued()) > 0 }, func() {
		ui.Column().Style(
			s.Padding(0, 0, blockFoot-queueTrim, composerPadSide),
			s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr { return s.MaxHeight(a.dockQueueCap()) }),
		).Children(func() {
			ui.Row().Style(s.Height(blockHead-queueTrim), s.Gap(gapTight), s.Margin(0, composerPadSide, 0, 0)).Children(func() {
				iconIn(iconQueue, colors.text2, toolIconSize)
				ui.Text("Queued").Style(s.FontSize(sizeUI), s.TextColor(colors.text2))
				ui.Box().Style(s.Grow(1), s.Height(hairline), s.Margin(0, 0, 0, gapTight), s.Background(colors.line2))
			})
			// Keep the scrollbar's hit area in the gutter, clear of Remove.
			list := ui.ScrollView().ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: composerPadSide})
			list.Style(s.Dynamic(func() s.Attr { return s.MaxHeight(a.dockQueueListCap()) })).Children(func() {
				ui.Column().Style(s.Padding(0, composerPadSide, 0, 0)).Children(func() {
					ui.For(a.convs.queued, func(m timeline.Queued) string { return string(m.ID) }, a.queueLine)
				})
			})
		})
	})
}

// takesBack reports whether a queued message can still be taken back. One that
// interrupts has taken effect.
func takesBack(m timeline.Queued) bool { return string(m.Source) != contract.MessageInterrupt }

// withPictures reports whether a queued message carries images.
func withPictures(m timeline.Queued) bool {
	return slices.ContainsFunc(m.Files, func(f contract.Attachment) bool { return f.Kind() == contract.AttachedImage })
}

// queueLine builds one queued message: its pictures, its words and its queueEnd,
// and while it waits its menu.
func (a *App) queueLine(m timeline.Queued) {
	line := ui.Row().Group().Style(s.Height(queueHeight(m)), s.Gap(queueApart))
	line.Children(func() {
		if withPictures(m) {
			a.queuePictures(m)
		} else {
			queueText(contract.PlainMarks(m.Text, m.Files)).Style(s.Basis(queueWordsLeast))
		}
		a.queueEnd(m)
	})
	if takesBack(m) {
		a.queueMenu(line, m.ID)
	}
}

// queueText builds the words of a queued message, cut to the room they have.
func queueText(words string) ui.Element {
	return ui.Text(words).Style(s.FontSize(sizeUI), s.TextColor(colors.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
}

// queuePictures builds a queued message with images: as many of them as its room
// holds, the count of the others, and its words.
func (a *App) queuePictures(m timeline.Queued) {
	pictures := slices.DeleteFunc(handedOf(&timeline.Item{Files: m.Files}), func(f handed) bool { return f.Kind() != contract.AttachedImage })
	words := queueWords(m)
	row := ui.Row()
	size := row.Size()
	fit := ui.NewMemo(func() thumbFit {
		room := cmp.Or(size.Get().Width, columnWidth)
		if words != "" {
			room -= gapLoose + queueWordsLeast
		}
		return thumbsIn(room, len(pictures))
	})
	row.Style(s.Height(s.Fill), s.Grow(1), s.Basis(queueThumbWidth+gapLoose+queueWordsLeast), s.MinWidth(0), s.Gap(gapLoose), s.Overflow(s.Clip)).Children(func() {
		for i, f := range pictures[:min(len(pictures), queueThumbs)] {
			ui.Show(func() bool { return i < fit.Get().shown }, func() {
				a.queueThumb(f).Style(s.Width(func() float32 { return fit.Get().width }))
			})
		}
		ui.Show(func() bool { return fit.Get().shown < len(pictures) }, func() {
			figuresOf(func() string { return moreThumbs(len(pictures) - fit.Get().shown) }, colors.text2).Tooltip(func() string {
				var names []string
				for _, f := range pictures[fit.Get().shown:] {
					names = append(names, thumbName(f))
				}
				return strings.Join(names, "\n")
			})
		})
		if words != "" {
			queueText(words)
		}
	})
}

// thumbFit is how many pictures of a queued message show, and how wide each is.
type thumbFit struct {
	shown int
	width float32
}

// thumbsIn fits count pictures into room, beside the number of those that do not
// show. The last one narrows to a square before it goes too.
func thumbsIn(room float32, count int) thumbFit {
	// A lone picture is more useful than a "+1". Let its words
	// shorten first when Overview leaves little room.
	if count == 1 {
		room = max(room, queueThumbHeight)
	}
	for shown := min(count, queueThumbs); shown > 0; shown-- {
		each, least := room-float32(shown-1)*gapLoose, float32(queueThumbWidth)
		if shown < count {
			each -= gapLoose + textWidth(moreThumbs(count-shown), sizeCaption)
		}
		if shown == 1 {
			least = queueThumbHeight
		}
		if each /= float32(shown); each >= least {
			return thumbFit{shown, min(each, queueThumbWidth)}
		}
	}
	return thumbFit{}
}

// moreThumbs counts the pictures that do not show.
func moreThumbs(n int) string { return "+" + strconv.Itoa(n) }

// queueThumb builds the picture of an image, or its icon while there is none.
func (a *App) queueThumb(f handed) ui.Element {
	name, picture := thumbName(f), a.thumbs.of(f)
	return ui.Box().Role(ui.RoleImage).Label(name).Tooltip(name).
		Style(s.Height(queueThumbHeight), s.NoShrink(true), s.Radius(queueThumbRadius), s.Overflow(s.Clip), s.Background(colors.fill), s.Align(s.Center), s.Justify(s.Center)).
		Children(func() {
			ui.Show(func() bool { return picture.Get() != nil }, func() {
				ui.Image(picture).Fit(ui.Cover).Style(filling)
			}, func() { fileIcon(f) })
		})
}

// thumbName names a picture by its Label, as the words of a message do, and by
// its file when that has a name.
func thumbName(f handed) string {
	if name := f.displayName(); name != f.Plain() {
		return f.Plain() + ", " + name
	}
	return f.Plain()
}

// queueWords is what a queued message says beside its pictures. The marks of
// pictures it starts with go, since these stand there. They stay when the words
// after them speak of a picture too, and so need each by its name.
func queueWords(m timeline.Queued) string {
	rest := sentWords(&timeline.Item{Text: m.Text, Files: m.Files})
	leading := strings.TrimSuffix(m.Text, rest)
	var words []string
	for _, f := range m.Files {
		if f.Kind() == contract.AttachedImage {
			if strings.Contains(rest, f.Mark()) {
				return contract.PlainMarks(m.Text, m.Files)
			}
		} else if strings.Contains(leading, f.Mark()) {
			words = append(words, f.Plain())
		}
	}
	if rest != "" {
		words = append(words, contract.PlainMarks(rest, m.Files))
	}
	return strings.Join(words, " ")
}

// queueMenu gives the line of a message that waits its menu: Edit and Remove.
func (a *App) queueMenu(line ui.Element, id models.MessageID) {
	a.popups.contextMenu(line, func(m *letterMenu) {
		m.Item("Edit", ui.KeyE).Icon(iconEdit).OnClick(func() { a.editQueued(id) })
		m.Item("Remove", ui.KeyR).Danger(iconClose).OnClick(func() { a.removeQueued(id) })
	})
}

// queueEnd builds the end of a queued message's line: when the message is
// taken, if that is not the next step, cut in a narrow column to the room of the
// buttons. With the pointer on the line or the keyboard in it, Edit and Remove of
// one that waits take the place of that note.
func (a *App) queueEnd(m timeline.Queued) {
	ui.Row().Style(s.Height(queueRow), s.Shrink(queueNoteYields), s.Justify(s.End), s.MinWidth(2*barHeight)).Children(func() {
		if note := queueNote(string(m.Source)); note != "" {
			label := ui.Text(note).Style(s.FontSize(sizeCaption), s.TextColor(colors.muted), s.SingleLine(true))
			if takesBack(m) {
				label.Style(s.GroupHover(s.Opacity(0)), s.GroupFocusWithin(s.Opacity(0)))
			}
		}
		if takesBack(m) {
			a.queueButtons(m)
		}
	})
}

// queueButtons builds Edit and Remove of a queued message. They end where the
// text of the block does.
func (a *App) queueButtons(m timeline.Queued) {
	ui.Row().Style(s.Position(s.Absolute), s.Right(0), s.Top((queueRow-barHeight)/2), onItsRow).Children(func() {
		rowButton("edit-"+string(m.ID), iconEdit, "Edit").OnClick(func() { a.editQueued(m.ID) })
		rowButton("remove-"+string(m.ID), iconClose, "Remove").OnClick(func() { a.removeQueued(m.ID) })
	})
}

// editQueued takes a queued message back into the composer.
func (a *App) editQueued(id models.MessageID) {
	asked := a.stands()
	a.withdraw(id, func(session string, back contract.Withdrawn) {
		m := unsent{session: session, why: "You took this message out of the queue.", text: back.Text, files: back.Attachments}
		if a.takeUp(m) && a.stands() == asked {
			a.draft.focus()
		}
	})
}

// removeQueued takes a queued message back for good.
func (a *App) removeQueued(id models.MessageID) {
	a.withdraw(id, func(string, contract.Withdrawn) {})
}

// withdraw takes a queued message of the open conversation back, and hands
// the conversation and the message to then.
func (a *App) withdraw(id models.MessageID, then func(session string, back contract.Withdrawn)) {
	cv := a.convs.currentPeek()
	if cv == nil {
		return
	}
	ask(a.daemon, func(daemon Backend, ctx context.Context) (contract.Withdrawn, error) {
		return daemon.Withdraw(ctx, cv.id, string(id))
	}, func(back contract.Withdrawn, err error) {
		switch {
		case err == nil:
			a.handing.discardSentByMessage(id)
			then(cv.id, back)
		case client.IsCode(err, string(models.CodeInvalidState)):
			// The Agent took the message first, and the conversation shows it.
		default:
			cv.problem.Set(problemOf("The message could not be taken back", err))
		}
	})
}
