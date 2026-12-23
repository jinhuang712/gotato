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

// The sizes of a segmented control of marks, in points: the height of a
// way, and the width of the whole control, which is the same on every row so
// that their edges line up.
const (
	markSegmentHeight = 28
	markControlWidth  = 288
)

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
