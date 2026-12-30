package window

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the comments on lines, in points.
const (
	// noteMost is the width of a comment under its line at most, and noteBeside its
	// width in the margin, with notePad around it.
	noteMost   = 560
	noteBeside = 236
	notePad    = 8
	// noteLines is how many lines a comment being written shows before it scrolls.
	noteLines = 8
	// adderSize is the size of the button that adds a comment.
	adderSize = 18
)

var iconComment = icon(`<path d="M3 4.5A1.5 1.5 0 0 1 4.5 3h7A1.5 1.5 0 0 1 13 4.5v5a1.5 1.5 0 0 1-1.5 1.5h-4l-3 2.5V11A1.5 1.5 0 0 1 3 9.5zM5.8 6h4.4M5.8 8.2h2.6"/>`)

// deskNotes is the comments on the lines that show, and the one the person writes.
// A nil one takes no comments.
type deskNotes struct {
	draft *draft
	// on is the line whose comment is being written, and quote the line's text.
	on    *ui.Signal[lineSpot]
	quote string
	// words are what the person wrote on a line and did not add yet, and typing says
	// that the keyboard is in the field, or goes there as it is made.
	words  map[lineSpot]*ui.Signal[string]
	typing bool
	// margin says that comments stand beside the code, and not under their line.
	margin func() bool
	// tall is how high each comment in the margin is, and at how far down the list its
	// line stands.
	tall *ui.Signal[map[lineSpot]float32]
	at   ui.Reader[map[lineSpot]float32]
}

func newDeskNotes(d *draft, words map[lineSpot]*ui.Signal[string], margin func() bool) *deskNotes {
	return &deskNotes{
		draft: d, on: ui.NewSignal(lineSpot{}), words: words, margin: margin,
		tall: ui.NewSignalFunc(map[lineSpot]float32{}, maps.Equal),
	}
}

// shows reports whether a line has a comment or one being written. A binding that
// calls it follows both.
func (n *deskNotes) shows(spot lineSpot) bool {
	if n == nil || spot == (lineSpot{}) {
		return false
	}
	_, has := commentOn(n.draft.comments(), spot)
	return has || n.on.Get() == spot
}

// commented are the lines of a row that have a comment.
func (n *deskNotes) commented(r deskRow) []lineSpot {
	return slices.DeleteFunc(r.spots(), func(spot lineSpot) bool { return !n.shows(spot) })
}

// under puts the comments under their lines, unless they stand in the margin.
func (n *deskNotes) under(rows []deskRow) []deskRow {
	if n == nil || n.margin() || len(n.draft.comments()) == 0 && n.on.Get() == (lineSpot{}) {
		return rows
	}
	out := make([]deskRow, 0, len(rows)+1)
	for _, r := range rows {
		out = append(out, r)
		for _, spot := range n.commented(r) {
			out = append(out, deskRow{kind: deskComment, path: r.path, line: r.lineOf(spot)})
		}
	}
	return out
}

// beside is the room the margin takes from the code.
func (n *deskNotes) beside() float32 {
	if n == nil || !n.margin() {
		return 0
	}
	return noteBeside + 2*notePad
}

// kept are the rows that stay made while they are out of view: a comment being
// written keeps its caret, and one in the margin reaches past its own row.
func (n *deskNotes) kept(rows []deskRow) []int {
	if n == nil {
		return nil
	}
	var out []int
	for i, r := range n.under(rows) {
		if len(n.commented(r)) > 0 {
			out = append(out, i)
		}
	}
	return out
}

// over leaves the margin beside a row free, and lifts one whose comment reaches down
// beside the rows under it.
func (n *deskNotes) over(r deskRow) s.Attr {
	if n == nil {
		return s.Of()
	}
	return s.Dynamic(func() s.Attr {
		if n.margin() && len(n.commented(r)) > 0 {
			return s.Of(s.Margin(0, n.beside(), 0, 0), s.ZIndex(1))
		}
		return s.Margin(0, n.beside(), 0, 0)
	})
}

// bar marks a line that has a comment at its start.
func (n *deskNotes) bar(spot lineSpot) {
	if n == nil {
		return
	}
	ui.Show(func() bool { return n.shows(spot) }, func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(markWide), s.Background(colors.warn))
	})
}

// adder builds the button that starts a comment on a line, which shows while the
// pointer is on the line.
func (n *deskNotes) adder(line codeLine) {
	if n == nil {
		return
	}
	name := "Comment on this line"
	switch no := strconv.Itoa(line.spot.no); {
	case line.spot.old && line.spot.no > 0:
		name = "Comment on old line " + no
	case line.spot.no > 0:
		name = "Comment on line " + no
	}
	ui.ButtonBase().Key("comment").Label(name).
		Style(s.Position(s.Absolute), s.Left((codeSign-adderSize)/2), s.Top((codePitch-adderSize)/2), s.Width(adderSize), s.Height(adderSize), s.Radius(radiusPick), solidLook,
			s.Align(s.Center), s.Justify(s.Center), onItsRow, s.Focused(s.Opacity(1))).
		OnClick(func() { n.write(line.spot, line.text) }).
		Children(func() { iconIn(iconPlus, colors.onSolid, iconSmall) })
}

// write starts a comment on a line, or changes the one there.
func (n *deskNotes) write(spot lineSpot, quote string) {
	if n.words[spot] == nil {
		note, _ := commentOn(n.draft.notes.Peek(), spot)
		n.words[spot] = ui.NewSignal(note.text)
	}
	n.quote, n.typing = quote, true
	n.on.Set(spot)
}

// add keeps the comment being written, and close leaves it: what the person wrote
// stands there when they come back to the line.
func (n *deskNotes) add() {
	spot := n.on.Peek()
	n.draft.comment(lineNote{spot: spot, quote: n.quote, text: n.words[spot].Peek()})
	delete(n.words, spot)
	n.on.Set(lineSpot{})
}

func (n *deskNotes) close() { n.on.Set(lineSpot{}) }

// row builds the comment on a line under it, in the column of the line. It stays
// where it is while the code scrolls sideways.
func (n *deskNotes) row(line codeLine, column func() (left, width float32)) {
	ui.Row().Style(s.Padding(notePad/2, notePad, notePad, codeSign+codeNumberEnd), s.Dynamic(func() s.Attr {
		left, width := column()
		return s.Of(s.Width(width), s.Margin(0, 0, 0, left))
	})).Children(func() {
		n.box(line).Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(noteMost))
	})
}

// marginOf builds the comments on the lines of a row in the margin: beside its line,
// or lower where the comment on a line above reaches so far.
func (n *deskNotes) marginOf(r deskRow, view ui.Reader[ui.Size], place *ui.ScrollState) {
	if n == nil {
		return
	}
	for _, spot := range r.spots() {
		ui.Show(func() bool { return n.margin() && n.shows(spot) }, func() {
			box := n.box(r.lineOf(spot))
			box.Style(s.Position(s.Absolute), s.Width(noteBeside), s.Dynamic(func() s.Attr {
				return s.Of(s.Left(place.X()+view.Get().Width-noteBeside-notePad), s.Top(n.lowered(spot)))
			}))
			size := box.Size()
			ui.Watch(func() float32 { return size.Get().Height }, func(tall, _ float32) {
				next := maps.Clone(n.tall.Peek())
				next[spot] = tall
				n.tall.Set(next)
			})
			ui.OnCleanup(func() {
				next := maps.Clone(n.tall.Peek())
				delete(next, spot)
				n.tall.Set(next)
			})
		})
	}
}

// follow keeps where the lines with a comment in the margin stand in a list, whose rows
// are as high as tall says.
func (n *deskNotes) follow(rows func() []deskRow, tall func(deskRow) float32) {
	if n == nil {
		return
	}
	n.at = ui.NewMemoFunc(func() map[lineSpot]float32 {
		out := map[lineSpot]float32{}
		if !n.margin() || len(n.draft.comments()) == 0 && n.on.Get() == (lineSpot{}) {
			return out
		}
		top := float32(0)
		for _, r := range rows() {
			for _, spot := range n.commented(r) {
				out[spot] = top
			}
			top += tall(r)
		}
		return out
	}, maps.Equal)
}

// lowered is how far under its line a comment in the margin stands, so that it is
// clear of those above it.
func (n *deskNotes) lowered(spot lineSpot) float32 {
	at, tall := n.at.Get(), n.tall.Get()
	// Both sides of a pair can have a comment, and that of the old side comes first.
	above := slices.SortedFunc(maps.Keys(at), func(a, b lineSpot) int {
		if at[a] == at[b] && a.old != b.old {
			if a.old {
				return -1
			}
			return 1
		}
		return cmp.Compare(at[a], at[b])
	})
	end := float32(0)
	for _, other := range above {
		top := max(end, at[other])
		if other == spot {
			return top - at[spot]
		}
		end = top + tall[other] + notePad/2
	}
	return 0
}

// box builds the comment on a line: what it says, or the field it is written in.
func (n *deskNotes) box(line codeLine) ui.Element {
	spot := line.spot
	box := ui.Column().Key("comment-box").Style(s.Radius(radiusControl), s.Padding(notePad, notePad+gapTight/2), s.Gap(gapTight/2), s.Background(colors.found), s.Shadow(s.BoxShadow{Spread: 1, Color: colors.foundNow}))
	box.Children(func() {
		ui.Show(func() bool { return n.on.Get() == spot }, func() { n.editor(spot) }, func() { n.said(line) })
	})
	return box
}

// said builds a comment that was added. Where the line reads otherwise by now, it names
// the one that the comment was written on, which is also what the Agent reads.
func (n *deskNotes) said(line codeLine) {
	spot := line.spot
	ui.DynamicOn(func() lineNote { note, _ := commentOn(n.draft.comments(), spot); return note }, func(note lineNote) {
		if was := strings.TrimSpace(note.quote); was != strings.TrimSpace(line.text) {
			ui.Text("Was: "+was).Style(sourceFont, s.FontSize(sizeCaption), s.TextColor(colors.muted), s.MinWidth(0))
		}
		ui.Text(note.text).Selectable().Style(s.FontSize(sizeUI), s.LineHeight(lineHeight))
		ui.Row().Style(s.Gap(gapLoose)).Children(func() {
			if spot.no > 0 {
				label("Line " + strconv.Itoa(spot.no))
			}
			noteAction("edit-comment", "Edit").OnClick(func() { n.write(spot, note.quote) })
			noteAction("remove-comment", "Remove").OnClick(func() {
				note.text = ""
				n.draft.comment(note)
			})
		})
	})
}

// noteAction builds a quiet button of a comment.
func noteAction(key, name string) ui.Element {
	return ui.ButtonBase().Key(key).Label(name).Style(s.Radius(radiusPick), s.TextColor(colors.muted), s.Hover(s.TextColor(colors.text))).
		Children(func() { ui.Text(name).Style(s.FontSize(sizeCaption), s.SingleLine(true)) })
}

// editor builds the field a comment is written in. Enter adds it, and Escape leaves
// it.
func (n *deskNotes) editor(spot lineSpot) {
	words := n.words[spot]
	field := ui.TextAreaBase(words).Lines(1, noteLines).Placeholder("What should change here?")
	field.Key("comment-field").Label("Comment").Style(s.FontSize(sizeUI), s.LineHeight(lineHeight))
	field.OnKey(func(k ui.KeyEvent) bool {
		// While a word is composed with an input method, the toolkit gives it both keys.
		switch {
		case k.Key == ui.KeyEnter && k.Mods == 0:
			n.add()
			return true
		case k.Key == ui.KeyEscape && k.Mods == 0:
			n.close()
			return true
		}
		return false
	})
	field.OnFocus(func(on bool) { n.typing = on })
	// [CONTRACT] a field that is made again as the file changes takes the keyboard only from itself.
	if n.typing {
		field.AutoFocus()
	}
	ui.Row().Style(s.Gap(gapTight), s.Justify(s.End)).Children(func() {
		textButton("cancel-comment", "Cancel", nil, nil).Label("Cancel").Style(s.Height(barHeight), s.FontSize(sizeCaption)).OnClick(func() {
			delete(n.words, spot)
			n.close()
		})
		solid(textButton("add-comment", "Add comment", nil, nil)).Label("Add comment").Style(s.Height(barHeight), s.FontSize(sizeCaption), s.Hover(s.Background(colors.solid), s.Opacity(sendHover))).OnClick(n.add)
	})
}
