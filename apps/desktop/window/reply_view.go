package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// shownAsItComes shows a reply's text the moment it arrives, with no pace
// and no fade that would lag behind the stream.
var shownAsItComes = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}

// replyLook is what a reply's Markdown is made with that changes while it
// shows: the size of its text, whether its code wraps, and the widest a
// column of its tables grows, in ems.
type replyLook struct {
	size   float32
	wrap   bool
	widest float32
}

// reply builds the model's reply as Markdown, which streams while the reply
// arrives. A reply cut off by an Interrupt is muted and says so. Its text
// is selected as one, and its menu copies and quotes it. Its tables fit the
// column, their cells wrapped. The Markdown reads its options as each block
// shows, so it is made anew when its look changes: the text size or the
// wrapping of code the person chose, or the widest its tables' columns may
// grow, as the toolkit lays a table out again only as a new view.
func (a *App) reply(v *streamView, it *timeline.Item) {
	cv := v.cv
	refs := a.handing.replyReferences(cv, it)
	col := ui.Column().Style(s.Gap(gapLoose)).Selectable().CopyData(copyWords)
	a.replyMenu(col, cv, it)
	cutOff := func() bool {
		cv.state()
		return it.CutOff
	}
	widest := fitTables(col, func() string {
		cv.state()
		if it.Streaming {
			return ""
		}
		return refs.source(it.Text, referenceMode{finding: v.finding()})
	}, v.theme)
	col.Children(func() {
		ui.DynamicOn(func() replyLook {
			size := a.prefs.bodySize()
			return replyLook{size: size, wrap: a.prefs.Get().WrapCode, widest: widest(size)}
		}, func(look replyLook) {
			a.replyMarkdown(v, it, refs, look, cutOff)
		})
		ui.Show(func() bool { return cutOff() && !cutOffFollowedByRunEnd(v.index.Get(), it.ID) }, func() { rule("Interrupted") })
	})
}

// [WORKAROUND] MyGo forces a hover underline on inline links. Move only that decoration out of view until it can be disabled without hiding strikethrough.
const noUnderline = 1e6

// replyMarkdown builds the streaming Markdown element for one reply with Find
// highlighting and muted opacity when cut off. Its links are references.
func (a *App) replyMarkdown(v *streamView, it *timeline.Item, refs *replyReferences, look replyLook, cutOff func() bool) {
	cv := v.cv
	theme := *v.theme
	theme.FontSize, theme.TableMaxColumn = look.size, look.widest
	opts := markdown.Options{
		Theme: &theme, Reveal: &shownAsItComes, ShareSelection: true, WrapCode: look.wrap, Block: refs.pictures,
		OnLink: refs.open, LinkMenu: refs.menu, LinkIcon: refs.icon, LinkColor: refs.ink, Preview: refs.tip,
	}
	md := markdown.Stream(func() string {
		cv.state()
		return refs.source(it.Text, referenceMode{live: it.Streaming, finding: v.finding()})
	}, func() bool {
		cv.state()
		return !it.Streaming
	}, &opts)
	md.HighlightText(&ui.TextHighlight{
		Terms: func() []string { return v.spot.Get().search().needles },
		Current: func() int {
			if spot := v.spot.Get(); spot.item == it.ID && v.found.Get().move == a.find.moves.Get() {
				return spot.nth
			}
			return -1
		},
		Color: colors.found, CurrentColor: colors.foundNow,
	})
	md.Style(chipFont, s.UnderlineOffset(noUnderline), ui.LiveOpacity(func() float32 {
		if cutOff() {
			return alphaMuted
		}
		return 1
	}))
}

// cutOffFollowedByRunEnd reports whether the reply id stands immediately before
// a Run-end row (or sits inside a work row whose Run ends right after, with at
// most one final cut-off reply between them), avoiding a duplicate Interrupted
// divider beside Stopped or a failure card.
func cutOffFollowedByRunEnd(ix streamIndex, id string) bool {
	inWork := false
	at, ok := ix.at[id]
	if !ok {
		at = slices.IndexFunc(ix.rows, func(r streamRow) bool {
			return r.kind == rowWork && slices.ContainsFunc(r.work, func(w *timeline.Item) bool { return w.ID == id })
		})
		if at < 0 {
			return false
		}
		inWork = true
	}
	if at+1 >= len(ix.rows) {
		return false
	}
	next := ix.rows[at+1]
	if next.kind == rowItem && next.item.Kind == timeline.ItemRunEnd {
		return true
	}
	if inWork && next.kind == rowItem && next.item.CutOff && at+2 < len(ix.rows) {
		after := ix.rows[at+2]
		return after.kind == rowItem && after.item.Kind == timeline.ItemRunEnd
	}
	return false
}
