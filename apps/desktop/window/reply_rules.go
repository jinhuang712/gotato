package window

import (
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// iconRule is a page with a check: a rule that holds.
var iconRule = icon(`<path d="M12.5 8.2V3.5a1 1 0 0 0-1-1h-7a1 1 0 0 0-1 1v9a1 1 0 0 0 1 1h3.2"/><path d="M6 5.6h4M6 8.2h2.4"/><path d="m9.4 11.9 1.5 1.5 2.7-3.2"/>`)

// The sizes of the list of a reply's rules, in points, and the most lines a
// rule, a whole file of instructions and where one holds take in it.
const (
	rulesGap   = 4
	rulesWidth = 440
	rulesTall  = 360
	ruleLines  = 3
	fileLines  = 2
	holdLines  = 2
)

// thought builds a thought that is all the work of row, with the rules of the
// reply under it at the other end of its line. The place of its mark is the one it
// had in the live work, so that its dots go out there.
func (a *App) thought(v *streamView, it *timeline.Item, key string, row func() streamRow) {
	thinkingLine(v, it, markAt{row: key, item: it.ID}, func(line func()) { a.besideRules(row, line) })
}

// besideRules builds a line of the stream with the rules of row at its other
// end, when it has any.
func (a *App) besideRules(row func() streamRow, line func()) {
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		line()
		ui.Spacer()
		ui.Show(func() bool { return len(row().rules) > 0 }, func() { a.rulesButton(func() []timeline.Rule { return row().rules }) })
	})
}

// rulesButton builds the button that says how many rules a reply was given, in
// the ink of the text when they are news, and opens their list.
func (a *App) rulesButton(rules func() []timeline.Rule) {
	open := ui.NewSignal(false)
	closeWithButton(open)
	label := func() string { text, _ := rulesLabel(rules()); return text }
	news := func() bool { _, news := rulesLabel(rules()); return news }
	b := ui.ButtonBase().Key("rules").Label(label).Style(s.NoShrink(true), s.Height(toolRow), s.Gap(gapTight-1), s.Radius(radiusPick+2), s.Padding(0, gapTight), s.Margin(0, -gapTight, 0, 0),
		s.FontSize(sizeUI), s.TextColor(colors.muted), s.When(news, s.TextColor(colors.text)), ground, s.When(open.Get, s.Background(colors.fill2)))
	b.Children(func() {
		ui.Icon(iconRule).Style(s.Width(toolIconSize), s.Height(toolIconSize))
		ui.Text(label).Style(s.SingleLine(true))
	})
	b.OnClick(func() { open.Set(!open.Peek()) })
	a.popups.popover(b, open, func(panel ui.Element) {
		floating(panel, radiusPanel).Style(s.Width(rulesWidth), panelMotion).FocusGroup(ui.Vertical)
		panel.Children(func() {
			scrolling(rulesTall, func() {
				ui.For(func() []timeline.Rule { return inOrder(rules()) }, ruleKey, func(r timeline.Rule) { a.ruleRow(r, open) })
			}).Style(s.Padding(panelPad))
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: rulesGap})
}

// ruleKey tells the rows of a list of rules apart, and a rule from what it was.
func ruleKey(r timeline.Rule) string {
	return strings.Join([]string{r.Path, r.Slug, string(r.State), r.Text}, "\n")
}

// ruleRow builds one rule of the list: what it says, then where it holds. A
// click opens its file.
func (a *App) ruleRow(r timeline.Rule, open *ui.Signal[bool]) {
	gone := r.State == timeline.RuleDropped || r.State == timeline.RuleLeft
	ink, under := colors.text, colors.text2
	if gone {
		ink, under = colors.muted, colors.muted
	}
	most := ruleLines
	if r.Slug == "" {
		most = fileLines
	}
	says, holds, opens := ruleWords(r.Text), a.ruleHolds(r), a.opener.opensRule(r.Path)
	row := ui.Row()
	if opens {
		row = ui.ButtonBase().Label(says+", "+holds).OnClick(func() {
			open.Set(false)
			a.opener.open(r.Path)
		}).Style(rowGround, s.Justify(s.Start))
	}
	row.Key("rule-"+r.Path+"#"+r.Slug).Group().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(gapLoose, gapLoose+2), s.Radius(radiusPick), s.Gap(gapLoose+2), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(says).Style(s.FontSize(sizeUI), s.LineHeight(leading), s.MaxLines(most), s.TextColor(ink), s.Strikethrough(gone))
			ui.Text(holds).Style(s.FontSize(sizeCaption), s.TextColor(under), s.MaxLines(holdLines))
		})
		if word := ruleNews[r.State]; word != "" {
			ui.Text(word).Style(s.FontSize(sizeCaption), s.FontWeight(weightMedium), s.TextColor(colors.text), s.NoShrink(true), s.Margin(1, 0, 0, 0))
		}
		// The room of the icon stays, so that the words beside it line up.
		ui.Box().Style(s.Width(launchSize), s.Height(launchSize), s.NoShrink(true), s.Margin(2, 0, 0, 0)).Children(func() {
			if opens {
				launchMark()
			}
		})
	})
}

// ruleNews are the words beside a rule that says something else than before.
var ruleNews = map[timeline.RuleState]string{timeline.RuleNew: "New", timeline.RuleChanged: "Changed"}

// ruleWords is what a rule says, without the marks of its Markdown and the
// empty lines.
func ruleWords(text string) string {
	lines := slices.DeleteFunc(strings.Split(plainText(text), "\n"), func(line string) bool { return strings.TrimSpace(line) == "" })
	return strings.Join(lines, "\n")
}

// ruleHolds says where a rule holds, or that it holds no more.
func (a *App) ruleHolds(r timeline.Rule) string {
	place := a.spaces.places().name(ruleFolder(r))
	switch {
	case r.State == timeline.RuleLeft:
		return "Left behind in " + place
	case r.State == timeline.RuleDropped:
		return "No longer holds"
	case r.Slug != "":
		return capitalized(a.spaces.reach(r.Layer, r.Paths, ruleFolder(r)))
	case r.Layer == contract.RuleScopeGlobal:
		return "From " + filepath.Base(r.Path) + ", for every project"
	}
	return "From " + filepath.Base(r.Path) + " in " + place
}

// ruleFolder is the folder a rule belongs to: the one over ".gotato/rules" for
// a rule, and its own for a file of instructions.
func ruleFolder(r timeline.Rule) string {
	dir := filepath.Dir(r.Path)
	if r.Slug == "" {
		return dir
	}
	return filepath.Dir(filepath.Dir(dir))
}
