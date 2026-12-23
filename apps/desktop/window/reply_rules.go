package window

import (
	"cmp"
	"os"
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

// ruleLeading is the height of a line of a rule's text, in sizes of its letters.
const ruleLeading = 1.4

// thought builds a thought that is all the work of row, with the rules of the
// reply under it at the other end of its line.
func (a *App) thought(cv *conversation, it *timeline.Item, row func() streamRow) {
	a.thinking(cv, it, func(line func()) { a.besideRules(row, line) })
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
		s.FontSize(sizeUI), s.TextColor(a.look.muted), s.When(news, s.TextColor(a.look.text)), ground, s.When(open.Get, s.Background(a.look.fill2)))
	b.Children(func() {
		ui.Icon(iconRule).Style(s.Width(toolIconSize), s.Height(toolIconSize))
		ui.Text(label).Style(s.SingleLine(true))
	})
	b.OnClick(func() { open.Set(!open.Peek()) })
	a.popups.popover(b, open, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(s.Width(rulesWidth), panelMotion).FocusGroup(ui.Vertical)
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
	ink, under := a.look.text, a.look.text2
	if gone {
		ink, under = a.look.muted, a.look.muted
	}
	most := ruleLines
	if r.Slug == "" {
		most = fileLines
	}
	says, holds, opens := ruleWords(r.Text), a.ruleHolds(r), a.opensRule(r.Path)
	row := ui.Row()
	if opens {
		row = ui.ButtonBase().Label(says+", "+holds).OnClick(func() {
			open.Set(false)
			a.cfg.OpenPath(r.Path)
		}).Style(rowGround, s.Justify(s.Start))
	}
	row.Key("rule-"+r.Path+"#"+r.Slug).Group().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(gapLoose, gapLoose+2), s.Radius(radiusPick), s.Gap(gapLoose+2), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(says).Style(s.FontSize(sizeUI), s.LineHeight(ruleLeading), s.MaxLines(most), s.TextColor(ink), s.Strikethrough(gone))
			ui.Text(holds).Style(s.FontSize(sizeCaption), s.TextColor(under), s.MaxLines(holdLines))
		})
		if word := ruleNews[r.State]; word != "" {
			ui.Text(word).Style(s.FontSize(sizeCaption), s.FontWeight(s.Weight(weightMedium)), s.TextColor(a.look.text), s.NoShrink(true), s.Margin(1, 0, 0, 0))
		}
		// The room of the icon stays, so that the words beside it line up.
		ui.Box().Style(s.Width(iconSize-2), s.Height(iconSize-2), s.NoShrink(true), s.Margin(2, 0, 0, 0)).Children(func() {
			if opens {
				ui.Icon(menuLaunch).Style(s.Width(iconSize-2), s.Height(iconSize-2), s.TextColor(a.look.text2), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
			}
		})
	})
}

// ruleNews are the words beside a rule that says something else than before.
var ruleNews = map[timeline.RuleState]string{timeline.RuleNew: "New", timeline.RuleChanged: "Changed"}

// opensRule reports whether the window opens the file at path as a rule's.
func (a *App) opensRule(path string) bool {
	// [SECURITY] the path is read from the conversation, and opening a script or an app would run it, so only a file of Markdown is opened.
	if a.cfg.OpenPath == nil || !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".md") {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// ruleWords is what a rule says, without the marks of its Markdown and the
// empty lines.
func ruleWords(text string) string {
	lines := slices.DeleteFunc(strings.Split(plainText(text), "\n"), func(line string) bool { return strings.TrimSpace(line) == "" })
	return strings.Join(lines, "\n")
}

// ruleHolds says where a rule holds, or that it holds no more.
func (a *App) ruleHolds(r timeline.Rule) string {
	place := a.spaces.placeNameOf(ruleFolder(r))
	switch {
	case r.State == timeline.RuleLeft:
		return "Left behind in " + place
	case r.State == timeline.RuleDropped:
		return "No longer holds"
	case r.Slug != "":
		return capitalized(a.reach(r.Layer, r.Paths, ruleFolder(r)))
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

// reach is what a rule holds for: the files of its globs, or everything, in
// every project or in the folder it belongs to.
func (a *App) reach(layer string, paths []string, folder string) string {
	files := filesOf(paths)
	switch {
	case layer != contract.RuleScopeGlobal:
		return cmp.Or(files, "everything") + " in " + a.spaces.placeNameOf(folder)
	case files == "":
		return "every project"
	}
	return files + " in every project"
}

// filesOf names the files that globs match: by their kind when each glob
// is one ending in any folder, such as "**/*.go", and by the globs otherwise.
// It is "" for no glob.
func filesOf(globs []string) string {
	var names []string
	for _, glob := range globs {
		name := fileKinds[strings.TrimPrefix(strings.TrimPrefix(glob, "**/"), "*")]
		if name == "" {
			return "files matching " + strings.Join(globs, ", ")
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return strings.Join(names, " and ") + " files"
}

// fileKinds are the kinds of the files a rule is often for, by their ending.
var fileKinds = map[string]string{
	".go": "Go", ".py": "Python", ".rs": "Rust", ".rb": "Ruby", ".java": "Java", ".kt": "Kotlin", ".swift": "Swift", ".php": "PHP", ".cs": "C#",
	".c": "C", ".cc": "C++", ".cpp": "C++", ".js": "JavaScript", ".jsx": "JavaScript", ".ts": "TypeScript", ".tsx": "TypeScript",
	".html": "HTML", ".css": "CSS", ".sql": "SQL", ".sh": "shell", ".md": "Markdown", ".json": "JSON", ".yaml": "YAML", ".yml": "YAML", ".toml": "TOML",
	".csv": "CSV", ".pdf": "PDF",
}

// movedLine builds the quiet line over a message of the person that says where
// the conversation works from there on, when that is another place than before.
func (a *App) movedLine(cv *conversation, it *timeline.Item) {
	ui.DynamicOn(func() string {
		cv.state()
		return a.movedWords(it.Moved)
	}, func(words string) {
		if words == "" {
			return
		}
		ui.Row().Key("moved").Style(s.Justify(s.End), s.Gap(gapTight-1), s.Padding(0, gapTight/2, gapLoose, 0), s.TextColor(a.look.text2)).Children(func() {
			ui.Icon(a.spaces.placeIcon(it.Moved.Folder)).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true))
			ui.Text(words).Style(s.FontSize(sizeCaption), s.SingleLine(true), s.MinWidth(0))
		})
	})
}

// movedWords says where a conversation works now, and nothing for no change.
func (a *App) movedWords(to *timeline.Place) string {
	switch {
	case to == nil:
		return ""
	case to.Name != "":
		return "Now working in " + to.Name
	case to.Folder == "":
		return "Now working without a folder"
	}
	return "Now working in " + folderBase(to.Folder, a.cfg.Home)
}
