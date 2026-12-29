package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes every view draws with, in points.
const (
	// radiusControl rounds a button, a row and a small block.
	radiusControl = 10
	// radiusPanel rounds what opens over the window from a click: a menu, a
	// list to pick from, the details of a card. radiusPick rounds a row of it,
	// which is so low that radiusControl would make its highlight a pill.
	radiusPanel = 7
	radiusPick  = 4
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
	// leading is the height of a line of a text that may take several, in
	// sizes of its letters.
	leading = 1.4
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
	// weightBold is the weight of a keyword in the code of an unfolded call,
	// as the code blocks of a reply draw it.
	weightBold = 600
)

// The shares of the text color that make every gray.
const (
	// In Dark, labels need more contrast on raised panels and tinted rows.
	// Keep the usual opacities for dimming controls in either appearance.
	alphaSecond     = 0.64
	alphaMuted      = 0.42
	alphaSecondDark = 0.82
	alphaMutedDark  = 0.64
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
	// alphaStateLight and alphaStateDark are the ground of a card or a problem
	// in the color of its state, in each appearance.
	alphaStateLight = 0.10
	alphaStateDark  = 0.13
	// alphaFound and alphaFoundNow are the ground of a match of the find
	// field and of its current match, in an amber of its own in each
	// appearance: weak enough for every color of code to be read on it.
	alphaFoundLight    = 0.20
	alphaFoundNowLight = 0.40
	alphaFoundDark     = 0.14
	alphaFoundNowDark  = 0.23
)

// look is the colors every view draws with. The window is one ground: the
// side panes and the conversation share it, and a hairline parts them. Every
// gray is one neutral ink at an opacity, a block is filled and has no border,
// and the primary action is drawn in the text color. Every hue is soft, so that
// nothing in the window glares. Each color is a pair,
// light and dark, which shows as the window's theme says while it paints, so
// a style holding one follows the appearance with no binding.
type look struct {
	// canvas is the conversation's ground, chrome the side panes', and raised
	// the ground of what floats over them.
	canvas, chrome, raised s.Color
	// text, text2 and muted are the three levels of text.
	text, text2, muted s.Color
	// fill and fill2 fill blocks; line and line2 separate rows.
	fill, fill2, line, line2 s.Color
	// solid is the primary action and onSolid the text on it.
	solid, onSolid s.Color
	// running, ok, warn and bad mark states. runningSoft, okSoft and badSoft are
	// the grounds of a conversation's card that runs, is done or failed, and
	// badSoft that of a problem too.
	running, ok, warn, bad       s.Color
	runningSoft, okSoft, badSoft s.Color
	// found is the ground of a match of the find field in a text, and
	// foundNow that of its current match: a soft amber, which shows on the
	// gray of the person's message as on the canvas.
	found, foundNow s.Color
	// parts are the colors of the parts of a request.
	parts [partCount]s.Color
	// contents are the colors of what the cost was spent on, by kind of content.
	// None is that of a kind of token, but for the output, which
	// is the same in both.
	contents [contentKinds]s.Color
	// shadow is the shadow under the composer and the popovers, and glint
	// the light on their upper edge.
	shadow, glint s.Color
}

// lightLook is the light appearance.
func lightLook() *look {
	ink := s.Hex("#1a1a1b")
	l := inked(ink, ink, alphaSecond, alphaMuted)
	l.canvas, l.chrome, l.raised = s.Hex("#ffffff"), s.Hex("#ffffff"), s.Hex("#ffffff")
	l.solid, l.onSolid = s.Hex("#1a1a1b"), s.Hex("#ffffff")
	l.glint = s.Hex("#ffffff").Alpha(0)
	l.warn = s.Hex("#7e6639")
	// Warn is dark, and grays what lies under small text: a mark is a lighter
	// shade of its hue.
	amber := s.Hex("#e6c78c")
	l.found, l.foundNow = amber.Alpha(alphaFoundLight), amber.Alpha(alphaFoundNowLight)
	// Small text needs a darker shade than the grounds, which it would gray.
	l.running, l.ok, l.bad = s.Hex("#4b6889"), s.Hex("#4b7041"), s.Hex("#a34a4f")
	l.runningSoft, l.okSoft, l.badSoft = s.Hex("#517094").Alpha(alphaStateLight), s.Hex("#55804a").Alpha(alphaStateLight), s.Hex("#b2565b").Alpha(alphaStateLight)
	l.parts = [partCount]s.Color{
		partInstructions: s.Hex("#516191"), partTools: s.Hex("#c6a972"), partSegments: s.Hex("#58a391"),
		partConversation: s.Hex("#89b0df"), partResults: s.Hex("#9f657b"), partNotices: s.Hex("#9078bf"),
	}
	l.contents = [contentKinds]s.Color{
		contentResults: l.parts[partResults], contentOutput: l.parts[partConversation], contentHistory: s.Hex("#cf7f56"),
		contentInstructions: s.Hex("#4f5a2a"), contentCompaction: s.Hex("#a8a8a8"), contentUser: s.Hex("#5448a8"),
	}
	l.shadow = s.RGBA(0, 0, 0, shadowLight)
	return l
}

// darkLook is the dark appearance.
func darkLook() *look {
	l := inked(s.Hex("#ededed"), s.Hex("#ffffff"), alphaSecondDark, alphaMutedDark)
	l.canvas, l.chrome, l.raised = s.Hex("#1e1e1f"), s.Hex("#1e1e1f"), s.Hex("#2a2a2c")
	l.solid, l.onSolid = s.Hex("#f2f2f2"), s.Hex("#111111")
	l.glint = s.Hex("#ffffff").Alpha(alphaGlint)
	l.warn = s.Hex("#c9ac7e")
	// Warn is pale, and looks gray where it is weak: a mark is a deeper amber.
	amber := s.Hex("#c98a1e")
	l.found, l.foundNow = amber.Alpha(alphaFoundDark), amber.Alpha(alphaFoundNowDark)
	l.running, l.ok, l.bad = s.Hex("#96b4d9"), s.Hex("#9cbf93"), s.Hex("#dc8d92")
	l.runningSoft, l.okSoft, l.badSoft = l.running.Alpha(alphaStateDark), l.ok.Alpha(alphaStateDark), l.bad.Alpha(alphaStateDark)
	l.parts = [partCount]s.Color{
		partInstructions: s.Hex("#596697"), partTools: s.Hex("#b49660"), partSegments: s.Hex("#297460"),
		partConversation: s.Hex("#6c93c0"), partResults: s.Hex("#b0748a"), partNotices: s.Hex("#b39adb"),
	}
	l.contents = [contentKinds]s.Color{
		contentResults: l.parts[partResults], contentOutput: l.parts[partConversation], contentHistory: s.Hex("#e8a681"),
		contentInstructions: s.Hex("#6f7a35"), contentCompaction: s.Hex("#a0a0a0"), contentUser: s.Hex("#7466bd"),
	}
	l.shadow = s.RGBA(0, 0, 0, shadowDark)
	return l
}

// The colors that are the same in both appearances, each for a reason of its
// own.
const (
	// alphaOnPicture is the opacity of the ground of what lies on a picture,
	// and alphaMenuShadow how dark the shadow of a menu is.
	alphaOnPicture  = 0.78
	alphaMenuShadow = 0.18
)

var (
	// onPicture is the ground of what lies on a picture, which may be of any
	// color, and onPictureText the text on it. A picture looks the same in both
	// appearances, so what lies on it does too.
	onPicture     = s.Hex("#141415").Alpha(alphaOnPicture)
	onPictureText = s.Hex("#ffffff")
	// paper is the line at the foot of a page of a file, and paperText its
	// text. A page is paper in both appearances.
	paper     = s.Hex("#ffffff")
	paperText = s.Hex("#1a1a1b")
	// menuShadow is the shadow under a menu: a black of one darkness in both
	// appearances.
	menuShadow = s.RGBA(0, 0, 0, alphaMenuShadow)
)

// shadowLight and shadowDark are how dark the shadow under a floating panel
// is in each appearance.
const (
	shadowLight = 0.12
	shadowDark  = 0.5
)

// inked derives the grays from the text color and from the ink that fills
// and separates.
func inked(text, ink s.Color, second, muted float32) *look {
	return &look{
		text:  text,
		text2: text.Alpha(second),
		muted: text.Alpha(muted),
		fill:  ink.Alpha(alphaFill),
		fill2: ink.Alpha(alphaFillStrong),
		line:  ink.Alpha(alphaLine),
		line2: ink.Alpha(alphaLineStrong),
	}
}

// paired joins the two appearances into the one look the views draw with.
func paired(l, d *look) *look {
	p := s.LightDark
	var parts [partCount]s.Color
	for i := range parts {
		parts[i] = p(l.parts[i], d.parts[i])
	}
	var contents [contentKinds]s.Color
	for i := range contents {
		contents[i] = p(l.contents[i], d.contents[i])
	}
	return &look{
		canvas: p(l.canvas, d.canvas), chrome: p(l.chrome, d.chrome), raised: p(l.raised, d.raised),
		text: p(l.text, d.text), text2: p(l.text2, d.text2), muted: p(l.muted, d.muted),
		fill: p(l.fill, d.fill), fill2: p(l.fill2, d.fill2), line: p(l.line, d.line), line2: p(l.line2, d.line2),
		solid: p(l.solid, d.solid), onSolid: p(l.onSolid, d.onSolid),
		running: p(l.running, d.running), ok: p(l.ok, d.ok), warn: p(l.warn, d.warn), bad: p(l.bad, d.bad),
		runningSoft: p(l.runningSoft, d.runningSoft), okSoft: p(l.okSoft, d.okSoft), badSoft: p(l.badSoft, d.badSoft),
		found: p(l.found, d.found), foundNow: p(l.foundNow, d.foundNow),
		shadow: p(l.shadow, d.shadow), glint: p(l.glint, d.glint), parts: parts, contents: contents,
	}
}

// The two appearances, their toolkit themes, and the look every view draws
// with. They are made once: the toolkit tells a fixed number of pairs apart.
var (
	lightColors, darkColors = lightLook(), darkLook()
	lightTheme, darkTheme   = lightColors.theme(ui.LightTheme()), darkColors.theme(ui.DarkTheme())
	colors                  = paired(lightColors, darkColors)
)

// theme is the toolkit's theme of one appearance, which its own widgets draw
// with: t, the toolkit's own theme of that appearance, in the look's colors.
func (l *look) theme(t *ui.Theme) *ui.Theme {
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

// followTheme themes the window as the person chose, light or dark, or as the
// system's appearance says, and again when the choice changes.
func (a *App) followTheme() {
	c := ui.Current()
	c.SetThemes(lightTheme, darkTheme)
	ui.Effect(func() {
		switch a.prefs.Get().Theme {
		case themeLight:
			c.SetTheme(lightTheme)
		case themeDark:
			c.SetTheme(darkTheme)
		default:
			c.SetTheme(nil)
		}
	})
}
