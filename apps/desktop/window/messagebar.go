package window

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The icons of what the person does to one message.
var (
	iconCopy = icon(`<rect x="5.5" y="5.5" width="8" height="8" rx="2"/><path d="M3.5 10.5a1 1 0 0 1-1-1v-6a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1"/>`)
	iconEdit = icon(`<path d="m10.8 2.7 2.5 2.5-7.6 7.6-3.2.7.7-3.2z"/>`)
	iconBack = icon(`<path d="M3 6.5h6.5a3.5 3.5 0 0 1 0 7h-3"/><path d="m5.8 3.5-3 3 3 3"/>`)
)

// The sizes of the bar under a message, in points: its height, the room
// between it and the message, and the room beside its time.
const (
	barHeight  = 24
	barGap     = 2
	barTimePad = 6
)

// barLook hides the bar under a message until the pointer is on the message
// or the keyboard in the bar. The bar keeps its room, so nothing moves.
var barLook = s.Of(s.Height(barHeight), s.Margin(barGap, 0, 0, 0), s.Gap(barGap), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))

// hasBar says a bar stands under the row, whose room parts it from the next.
func (r streamRow) hasBar() bool {
	return r.item != nil && (r.item.Kind == timeline.ItemUser || r.item.Kind == timeline.ItemReply)
}

// userMessage builds the person's message, under where the conversation works
// from there on when that is another place, with its bar: its time, Copy, and
// for a message that started a Run, Edit, Rewind and Fork. The arrows between
// its versions stand beside the bar.
func (a *App) userMessage(cv *conversation, it *timeline.Item) {
	a.movedLine(cv, it)
	ui.Row().Children(func() {
		ui.Spacer()
		ui.Column().Group().Style(s.Align(s.End), s.MinWidth(0)).Children(func() {
			a.userBubble(cv, it)
			ui.Row().Children(func() {
				ui.Row().Key("bar-" + it.ID).Style(barLook).Children(func() {
					a.barTime(cv, it)
					a.barCopy(it.ID, func() string { return contract.PlainMarks(it.Text, it.Files) })
					if it.StartsRun {
						a.barAction("edit-"+it.ID, iconEdit, "Edit").OnClick(func() { a.editMessage(it) })
						a.barAction("rewind-"+it.ID, iconBack, "Rewind to here").OnClick(func() { a.rewindTo(it) })
						a.barButton("fork-"+it.ID, iconFork, "Fork from here").OnClick(func() { a.forkFrom(cv, it) })
					}
				})
				a.versions(cv, it)
			})
		})
	})
}

// replyMessage builds the model's reply with its bar, which holds its time
// and Copy once the reply is whole.
func (a *App) replyMessage(cv *conversation, it *timeline.Item) {
	ui.Column().Group().Children(func() {
		a.reply(cv, it)
		ui.Row().Key("bar-" + it.ID).Style(barLook).Children(func() {
			ui.Show(func() bool {
				cv.state()
				return !it.Streaming
			}, func() {
				a.barCopy(it.ID, func() string { return plainText(it.Text) })
				a.barTime(cv, it)
			})
		})
	})
}

// barTime builds the time of a message.
func (a *App) barTime(cv *conversation, it *timeline.Item) {
	ui.Text(func() string {
		cv.state()
		return messageTime(it.At, a.cfg.Now())
	}).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.FontFeatures("tnum"), s.SingleLine(true), s.Padding(0, barTimePad))
}

// messageTime is the time of a message in the clock of now: the hour today,
// with the day before today, and with the year before this one.
func messageTime(at, now time.Time) string {
	at = at.In(now.Location())
	switch {
	case at.Year() != now.Year():
		return at.Format("Jan 2 2006, 15:04")
	case at.YearDay() != now.YearDay():
		return at.Format("Jan 2, 15:04")
	}
	return at.Format("15:04")
}

// barCopy builds the button that copies a message's text.
func (a *App) barCopy(id string, text func() string) {
	c := ui.Current()
	a.barButton("copy-"+id, iconCopy, "Copy").OnClick(func() { c.WriteClipboard(text()) })
}

// barAction builds a button that changes where the conversation stands,
// which is off while a Run goes and says so.
func (a *App) barAction(key string, svg *ui.SVG, label string) ui.Element {
	return a.barButton(key, svg, label).Disabled(a.running).Tooltip(func() string {
		if a.running() {
			return "Stop the task first"
		}
		return label
	})
}

// barButton builds an iconButton of the bar's height.
func (a *App) barButton(key string, svg *ui.SVG, label string) ui.Element {
	return a.iconButton(key, svg, label).Style(s.Width(barHeight), s.Height(barHeight), s.Radius(radiusControl-2))
}
