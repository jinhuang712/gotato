package window

import (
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

// The room between the bar under a message and the message, and beside its time,
// in points. The bar is as high as its buttons.
const (
	barGap     = 2
	barTimePad = 6
)

// barLook hides the bar under a message until the pointer is on the message
// or the keyboard in the bar. The bar keeps its room, so nothing moves.
var barLook = s.Of(s.Height(barHeight), s.Margin(barGap, 0, 0, 0), s.Gap(barGap), onItsRow)

// gapAfter leaves space between rows unless the message bar already does.
func (r streamRow) gapAfter() float32 {
	if r.asks() || r.answers() {
		return 0
	}
	return streamGap
}

// userMessage builds a message to the Agent, under where the conversation works
// from there on when that is another place, and under who sent it when that is not
// the person, with its bar: its time, Copy, and for a message that started a Run,
// Edit, Rewind and Fork. The arrows between its versions stand beside the bar.
func (a *App) userMessage(v *streamView, it *timeline.Item) {
	cv := v.cv
	a.movedLine(cv, it)
	a.senderLine(it)
	ui.Row().Children(func() {
		ui.Spacer()
		ui.Column().Group().Style(s.Align(s.End), s.MinWidth(0)).Children(func() {
			a.userBubble(v, it)
			ui.Row().Children(func() {
				ui.Row().Key("bar-" + it.ID).Style(barLook).Children(func() {
					a.barTime(cv, it)
					barCopy(it.ID, func() string { return contract.PlainMarks(it.Text, it.Files) })
					if it.StartsRun {
						if !ui.Untrack(a.convs.locked) {
							a.barAction("edit-"+it.ID, iconEdit, "Edit").OnClick(func() { a.editMessage(it) })
							a.barAction("rewind-"+it.ID, iconBack, "Rewind to here").OnClick(func() { a.draft.rewindTo(it) })
						}
						barButton("fork-"+it.ID, iconFork, "Fork from here").OnClick(func() { a.forkFrom(cv, it) })
					}
				})
				a.versions(v, it)
			})
		})
	})
}

// replyMessage builds the model's reply with its bar, which holds its time
// and Copy once the reply is whole.
func (a *App) replyMessage(v *streamView, it *timeline.Item) {
	ui.Column().Group().Children(func() {
		a.reply(v, it)
		ui.Row().Key("bar-" + it.ID).Style(barLook).Children(func() {
			ui.Show(func() bool {
				v.cv.state()
				return !it.Streaming
			}, func() {
				barCopy(it.ID, func() string { return plainText(it.Text) })
				a.barTime(v.cv, it)
			})
		})
	})
}

// barTime builds the time of a message.
func (a *App) barTime(cv *conversation, it *timeline.Item) {
	ui.Text(func() string {
		cv.state()
		return a.now.moment(it.At)
	}).Style(s.FontSize(sizeCaption), s.TextColor(colors.muted), s.FontFeatures("tnum"), s.SingleLine(true), s.Padding(0, barTimePad))
}

// barCopy builds the button that copies a message's text.
func barCopy(id string, text func() string) {
	c := ui.Current()
	barButton("copy-"+id, iconCopy, "Copy").OnClick(func() { c.WriteClipboard(text()) })
}

// barAction builds a button that changes where the conversation stands,
// which is off while a Run goes and says so.
func (a *App) barAction(key string, svg *ui.SVG, label string) ui.Element {
	return barButton(key, svg, label).Disabled(a.convs.running).Tooltip(func() string {
		if a.convs.running() {
			return "Stop the task first"
		}
		return label
	})
}
