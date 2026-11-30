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
	radiusComposer = 16
	// sizeBody is the text of the conversation, sizeUI the text of controls,
	// sizeCaption the text of labels and sizeCode the text of code.
	sizeBody    = 15
	sizeUI      = 13
	sizeCaption = 12
	sizeCode    = 12.5
	// columnWidth is the widest the reading column gets: a narrow measure,
	// about 80 characters of the conversation's text. bubbleWidth is the
	// widest the person's message gets.
	columnWidth = 660
	bubbleWidth = 510
	// sidebarWidth and overviewWidth are the widths of the two side panes.
	sidebarWidth  = 236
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
	alphaSecond = 0.64
	alphaMuted  = 0.42
	// alphaFill and alphaFillStrong fill a block, and a row that is hovered
	// or selected, or the person's message.
	alphaFill       = 0.045
	alphaFillStrong = 0.08
	// alphaLine and alphaLineStrong draw a separator, and the edge of a
	// floating panel.
	alphaLine       = 0.07
	alphaLineStrong = 0.12
	// alphaGlint is the light on the upper edge of a floating panel.
	alphaGlint = 0.05
)

// look is the colors of one appearance. The window is one ground: the side
// panes and the conversation share it, and a hairline parts them. Every gray
// is one neutral ink at an opacity, a block is filled and has no border, and
// the primary action is drawn in the text color.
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
	// shadow is the shadow under the composer and the popovers, and glint
	// the light on their upper edge.
	shadow, glint ui.Color
}

// lightLook is the light appearance.
func lightLook() *look {
	ink := ui.Hex("#1a1a1b")
	l := inked(ink, ink)
	l.canvas, l.chrome, l.raised = ui.Hex("#ffffff"), ui.Hex("#ffffff"), ui.Hex("#ffffff")
	l.solid, l.onSolid = ui.Hex("#1a1a1b"), ui.Hex("#ffffff")
	l.glint = ui.RGBA(1, 1, 1, 0)
	l.ok, l.warn, l.bad = ui.Hex("#1d9a55"), ui.Hex("#a86400"), ui.Hex("#cf2f38")
	l.warnSoft, l.badSoft = ui.Hex("#fff5dd"), ui.Hex("#fdeeee")
	l.shadow = ui.RGBA(0, 0, 0, shadowLight)
	return l
}

// darkLook is the dark appearance.
func darkLook() *look {
	l := inked(ui.Hex("#ededed"), ui.Hex("#ffffff"))
	l.dark = true
	l.canvas, l.chrome, l.raised = ui.Hex("#1e1e1f"), ui.Hex("#1e1e1f"), ui.Hex("#2a2a2c")
	l.solid, l.onSolid = ui.Hex("#f2f2f2"), ui.Hex("#111111")
	l.glint = ui.RGBA(1, 1, 1, alphaGlint)
	l.ok, l.warn, l.bad = ui.Hex("#46cf85"), ui.Hex("#f0b343"), ui.Hex("#f47a80")
	l.warnSoft, l.badSoft = ui.Hex("#2a2110"), ui.Hex("#2b1517")
	l.shadow = ui.RGBA(0, 0, 0, shadowDark)
	return l
}

// shadowLight and shadowDark are how dark the shadow under a floating panel
// is in each appearance.
const (
	shadowLight = 0.12
	shadowDark  = 0.5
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

// useLook picks the look of the theme the person chose, "light" or "dark",
// or the one that follows the system's appearance, and themes the frame with
// it. The system's appearance is read before the frame is themed.
func useLook(c *ui.Context, theme string) *look {
	dark := c.Theme().Dark
	switch theme {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	l := lightLook()
	if dark {
		l = darkLook()
	}
	c.SetTheme(l.theme())
	return l
}
