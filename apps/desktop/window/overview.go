package window

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of the Overview pane, in points.
const (
	// overviewPad is the room around the pane's cards, and overviewGap the
	// room between two of them.
	overviewPad = 14
	overviewGap = 8
	// cardRow is the height of one line of a card.
	cardRow = 22
	// lineGap is the room between two lines of facts in a card.
	lineGap = 3
	// listMax is the most lines a card lists before it says how many
	// more there are.
	listMax = 6
)

// overview builds the right pane: what code knows about the open
// conversation, with no token spent on it, in cards. A card shows once it has
// something to say.
func (a *App) overview(cv *conversation) {
	ui.ScrollView().Style(s.Width(overviewWidth), s.NoShrink(true), s.Background(a.look.chrome)).Children(func() {
		ui.Column().Style(s.Padding(headerHeight, overviewPad, overviewPad, overviewPad), s.Gap(overviewGap)).Children(func() {
			if cv == nil {
				a.label("Nothing yet")
				return
			}
			ledger := ui.NewMemoFunc(func() timeline.Ledger { return cv.state().Ledger() }, ledgerEqual)
			a.cardsIn(placeSidebar)
			a.listCard("Files", func() []string { return a.relative(cv, ledger.Get().Read) }, "%d read")
			a.listCard("Skills", func() []string { return ledger.Get().Skills }, "%d loaded")
		})
	})
}

// ledgerEqual reports whether two ledgers hold the same files read and skills,
// which the lists of the pane show.
func ledgerEqual(x, y timeline.Ledger) bool {
	return slices.Equal(x.Read, y.Read) && slices.Equal(x.Skills, y.Skills)
}

// section builds one section of a page: a title and its lines under it. It
// has no ground and no edge.
func (a *App) section(title string, lines func()) {
	ui.Column().Children(func() {
		ui.Row().Style(s.Height(cardRow + 4)).Children(func() {
			ui.Text(title).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		})
		lines()
	})
}

// cardOf builds a card of the sidebar that lists lines under its title and a
// fact.
func (a *App) cardOf(title string, fact func() string, lines func()) {
	ui.Column().Style(cardEdge, s.Padding(cardPadY, cardPadX)).Children(func() {
		a.cardTitle(title, fact, a.look.muted)
		ui.Column().Style(s.Margin(gapTight, 0, 0, 0)).Children(lines)
	})
}

// factLabel builds a label of figures that shows while text says
// something.
func (a *App) factLabel(text func() string) {
	line := ui.NewMemo(text)
	ui.Show(func() bool { return line.Get() != "" }, func() {
		a.labelOf(line.Get).Style(s.FontFeatures("tnum"))
	})
}

// firstLines are the lines a card lists: at most listMax of them.
func firstLines[T any](lines []T) []T {
	return lines[:min(len(lines), listMax)]
}

// moreLine builds the line that says how many lines past listMax a card
// does not list, while count is past it.
func (a *App) moreLine(count func() int) {
	ui.Show(func() bool { return count() > listMax }, func() {
		a.labelOf(func() string { return fmt.Sprintf("%d more", count()-listMax) })
	})
}

// listCard builds a card that lists the lines lines returns, each once, with
// a fact of their count written by the format count. It shows while it has
// a line.
func (a *App) listCard(title string, lines func() []string, count string) {
	ui.Show(func() bool { return len(lines()) > 0 }, func() {
		a.cardOf(title, func() string { return fmt.Sprintf(count, len(lines())) }, func() {
			ui.For(func() []string { return firstLines(lines()) }, func(line string) string { return line }, func(line string) {
				ui.Row().Style(s.Height(cardRow)).Children(func() { a.pathLine(line) })
			})
			a.moreLine(func() int { return len(lines()) })
		})
	})
}

// pathLine builds one path or command in the code font, cut in its middle
// when it is too long.
func (a *App) pathLine(text string) {
	ui.Text(text).Style(s.Font("monospace"), s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
}

// relative writes paths relative to the conversation's folder, and one
// outside it with the home directory as "~".
func (a *App) relative(cv *conversation, paths []string) []string {
	root := a.workspaceOf(cv)
	out := make([]string, len(paths))
	for i, p := range paths {
		if rest, ok := strings.CutPrefix(p, root+"/"); ok {
			out[i] = rest
			continue
		}
		out[i] = a.short(p)
	}
	return out
}

// pathMenu gives a row of a file the menu a right click opens: copy its
// path, and show it in Finder when the window can.
func (a *App) pathMenu(row ui.Element, path string) {
	c := ui.Current()
	row.PopoverMenu(func(m *ui.Menu) {
		menuLook(m)
		m.Item("Copy path").OnClick(func() { c.WriteClipboard(path) })
		if a.cfg.Reveal != nil {
			m.Item("Reveal in Finder").OnClick(func() { a.cfg.Reveal(path) })
		}
	})
}
