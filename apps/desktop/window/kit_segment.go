package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// segmentInset is the room between the edge of a segmented control and its
// thumb, in points.
const segmentInset = 2

// segmentHeight is the height of one choice of a segmented control, in
// points: a row of a panel less the control's padding.
const segmentHeight = menuRow - 2*segmentInset

// segmentFrame makes a segmented control, whose choice is the one at the index
// that chosen holds: the ground its thumb slides on, whose corners follow the
// thumb's. Its caller gives the Group a width, a label and its segments.
func (k *kit) segmentFrame(chosen *ui.Signal[int]) *ui.SegmentedParts {
	seg := ui.SegmentedBase(chosen)
	seg.Group.Style(s.Padding(segmentInset), s.Radius(radiusPick+segmentInset), s.Background(k.look.fill))
	return seg
}

// segment builds one choice of a segmented control, which holds the thumb
// while chosen says so; the thumb slides to it from the one chosen before in
// the same control.
func (k *kit) segment(seg ui.Element, control, name string, chosen func() bool) {
	k.segmentOf(seg, control, chosen, func() { ui.Text(name).Style(s.SingleLine(true)) })
}

// segmentOf is segment with what build makes in place of a name.
func (k *kit) segmentOf(seg ui.Element, control string, chosen func() bool, build func()) {
	seg.Style(s.Width(0), s.Grow(1), s.MaxLines(1), s.Height(segmentHeight), s.Radius(radiusPick), s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(sizeCaption), s.TextColor(k.look.text2), s.Checked(s.TextColor(k.look.text), underWays)).
		Children(func() {
			ui.Show(chosen, k.segmentThumb(control))
			build()
		})
}

// segmentThumb returns the builder of the thumb of a segmented control,
// under the choice that holds it.
func (k *kit) segmentThumb(control string) func() {
	return func() {
		ui.Box().Key("thumb").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(radiusPick), s.Background(k.look.raised),
			s.Shadow(s.BoxShadow{Spread: hairline, Color: k.look.line2}), s.ZIndex(-1), thumbMotion(control))
	}
}

// underWays paints the choice that holds the thumb under the others, so the
// thumb passes under their names as it slides to it.
var underWays = s.ZIndex(-1)

// thumbMotion slides the thumb of a segmented control from the choice it
// left to the one chosen.
func thumbMotion(control string) s.Attr {
	return ui.Animate(&ui.Transition{Match: segmentThumb{control}, Animation: foldMotion, Position: true, Size: true, Colors: true, Shadow: true})
}

// segmentThumb is the identity a thumb keeps as it slides: one of its own
// for each control, as the toolkit keeps where one identity showed last.
type segmentThumb struct{ control string }

// lookWays are the ways one choice of the window's look can go: their
// names, whether the way at an index is the one chosen, how to choose it,
// and the mark, an icon or a letter, that stands beside its name.
type lookWays struct {
	labels []string
	chosen func(i int) bool
	pick   func(i int)
	mark   func(i int)
}

// chosenWay is the index of the way chosen, the first when none is.
func (w lookWays) chosenWay() int {
	for i := range w.labels {
		if w.chosen(i) {
			return i
		}
	}
	return 0
}

// followWay returns the index of the way chosen as a signal a segmented
// control moves, which follows the preference and sets it.
func followWay(ways lookWays) *ui.Signal[int] {
	chosen := ui.NewSignal(ui.Untrack(ways.chosenWay))
	ui.Watch(ways.chosenWay, func(v, _ int) { chosen.Set(v) })
	ui.Watch(chosen.Get, func(v, _ int) {
		if !ways.chosen(v) {
			ways.pick(v)
		}
	})
	return chosen
}

// The sizes of a segmented control of marks, in points: the height of a
// way, and the width of the whole control, which is the same on every row so
// that their edges line up.
const (
	markSegmentHeight = 28
	markControlWidth  = 288
)

// lookChoice builds one choice of how the window looks as a row of its
// page: its name on the left, and on the right its ways as a segmented
// control whose thumb slides to the way chosen. The ways share its width evenly.
func (k *kit) lookChoice(key, name string, ways lookWays) {
	k.controlRow(key, name, func() {
		chosen := followWay(ways)
		seg := k.segmentFrame(chosen)
		seg.Group.Key(key + "-ways").Style(s.Width(markControlWidth)).Children(func() {
			for i, label := range ways.labels {
				k.markSegment(seg.Segment(), key, label, func() bool { return chosen.Get() == i }, func() { ways.mark(i) })
			}
		})
	})
}

// markSegment builds one way of a segmented control of marks: its mark
// and its name, over the thumb while on says so.
func (k *kit) markSegment(way ui.Element, control, label string, on func() bool, mark func()) {
	way.Label(label).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(markSegmentHeight), s.Radius(radiusPick), s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(sizeUI), s.TextColor(k.look.text2), s.Checked(s.TextColor(k.look.text), underWays)).
		Children(func() {
			ui.Show(on, k.segmentThumb(control))
			ui.Row().Style(s.Gap(gapTight), s.Align(s.Center)).Children(func() {
				mark()
				ui.Text(label).Style(s.SingleLine(true))
			})
		})
}
