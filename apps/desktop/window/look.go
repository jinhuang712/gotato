package window

import "github.com/egoist/mygo/ui"

// The sizes every view draws with, in points.
const (
	// radiusControl rounds a button, a row and a small block.
	radiusControl = 10
	// radiusBlock rounds a block that holds several lines.
	radiusBlock = 14
	// radiusBubble rounds the person's message.
	radiusBubble = 18
	// radiusComposer rounds the composer.
	radiusComposer = 22
	// sizeBody is the text of the conversation, sizeUI the text of controls,
	// sizeCaption the text of labels and sizeCode the text of code.
	sizeBody    = 14
	sizeUI      = 13
	sizeCaption = 12
	sizeCode    = 12.5
	// columnWidth is the widest the reading column gets, and bubbleWidth the
	// widest the person's message gets.
	columnWidth = 760
	bubbleWidth = 520
	// sidebarWidth and overviewWidth are the widths of the two side panes.
	sidebarWidth  = 244
	overviewWidth = 300
	// headerHeight is the height of the bar over the conversation.
	headerHeight = 44
	// controlHeight is the height of a button in a bar.
	controlHeight = 28
	// weightMedium is the weight of a label that stands out.
	weightMedium = 500
)

// The shares of the text color that make every gray.
const (
	// alphaSecond and alphaMuted are secondary and muted text.
	alphaSecond = 0.7
	alphaMuted  = 0.5
	// alphaFill and alphaFillStrong fill a block, and a row that is hovered
	// or selected.
	alphaFill       = 0.05
	alphaFillStrong = 0.09
	// alphaLine and alphaLineStrong draw a separator, and the edge of a
	// floating panel.
	alphaLine       = 0.08
	alphaLineStrong = 0.12
)

// look is the colors of one appearance. Every gray is one ink at an opacity,
// a block is filled and has no border, and the primary action is drawn in
// the text color.
type look struct {
	dark bool
	// canvas is the conversation's ground, chrome the side panes', and raised
	// the ground of what floats over them.
	canvas, chrome, raised ui.Color
	// text, text2 and muted are the three levels of text.
	text, text2, muted ui.Color
	// fill and fill2 fill blocks; line and line2 separate rows.
	fill, fill2, line, line2 ui.Color
	// solid is the primary action and onSolid the text on it.
	solid, onSolid ui.Color
	// ok, warn and bad mark states; warnSoft and badSoft are their grounds.
	ok, warn, warnSoft, bad, badSoft ui.Color
	// shadow is the shadow under the composer and the popovers.
	shadow ui.Color
}

// lightLook is the light appearance.
func lightLook() *look {
	ink := ui.Hex("#1a1c1f")
	l := inked(ink, ink)
	l.canvas, l.chrome, l.raised = ui.Hex("#ffffff"), ui.Hex("#f9f9f9"), ui.Hex("#ffffff")
	l.solid, l.onSolid = ui.Hex("#181818"), ui.Hex("#ffffff")
	l.ok, l.warn, l.bad = ui.Hex("#1d9a55"), ui.Hex("#a86400"), ui.Hex("#cf2f38")
	l.warnSoft, l.badSoft = ui.Hex("#fff5dd"), ui.Hex("#fdeeee")
	l.shadow = ui.RGBA(0, 0, 0, shadowLight)
	return l
}

// darkLook is the dark appearance.
func darkLook() *look {
	l := inked(ui.Hex("#dfdfdf"), ui.Hex("#ffffff"))
	l.dark = true
	l.canvas, l.chrome, l.raised = ui.Hex("#181818"), ui.Hex("#0d0d0d"), ui.Hex("#212121")
	l.solid, l.onSolid = ui.Hex("#f3f3f3"), ui.Hex("#0d0d0d")
	l.ok, l.warn, l.bad = ui.Hex("#46cf85"), ui.Hex("#f0b343"), ui.Hex("#f47a80")
	l.warnSoft, l.badSoft = ui.Hex("#2a2110"), ui.Hex("#2b1517")
	l.shadow = ui.RGBA(0, 0, 0, shadowDark)
	return l
}

// shadowLight and shadowDark are how dark the shadow under a floating panel
// is in each appearance.
const (
	shadowLight = 0.1
	shadowDark  = 0.35
)

// inked derives the grays from the text color and from the ink that fills
// and separates.
func inked(text, ink ui.Color) *look {
	return &look{
		text:  text,
		text2: text.Alpha(alphaSecond),
		muted: text.Alpha(alphaMuted),
		fill:  ink.Alpha(alphaFill),
		fill2: ink.Alpha(alphaFillStrong),
		line:  ink.Alpha(alphaLine),
		line2: ink.Alpha(alphaLineStrong),
	}
}

// theme is the toolkit's theme of the look, which its own widgets draw with.
func (l *look) theme() *ui.Theme {
	t := ui.LightTheme()
	if l.dark {
		t = ui.DarkTheme()
	}
	t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = l.canvas, l.fill, l.fill2, l.line2
	t.Border, t.Text, t.TextMuted = l.line2, l.text, l.muted
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = l.solid, l.solid, l.solid, l.onSolid
	t.InactiveAccent = l.solid
	t.Danger, t.Warning, t.Success = l.bad, l.warn, l.ok
	t.Selection, t.Focus = l.line2, l.muted
	t.Inverse, t.InverseText = l.solid, l.onSolid
	t.Scrollbar = l.line2
	t.Radius, t.FontSize = radiusControl, sizeUI
	return t
}

// useLook picks the look that follows the system's appearance and themes the
// frame with it.
func useLook(c *ui.Context) *look {
	l := lightLook()
	if c.Theme().Dark {
		l = darkLook()
	}
	c.SetTheme(l.theme())
	return l
}
