package window

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the rules field, in points: how many lines it is at least,
// and how long after the last key the rules are saved.
const (
	rulesLines = 5
	rulesPause = 800 * time.Millisecond
	// rulesMaxLines is the most lines the field grows to before it scrolls.
	rulesMaxLines = 40
)

// rulesFolder is where a place keeps its rules, a file each.
const rulesFolder = ".gotato/rules"

// rulesSection builds the rules of a Workspace: the field, and under it the
// line that says why they are not saved, when something is wrong. The rules
// are saved while the person types, as the field loses the focus and as the
// view closes.
func (s *spaceState) rulesSection(id string, info *ui.Memo[contract.WorkspaceInfo]) {
	w, _ := s.byID(id)
	d := s.draftOf(w)
	d.clock = ui.Current()
	ui.OnCleanup(func() { s.saveRules(d) })
	s.a.section("Rules", func() {
		ui.Column().Style(style.Gap(gapTight)).Children(func() {
			ui.TextAreaBase(d.text).Lines(rulesLines, rulesMaxLines).Placeholder("What should every conversation here know or do?").
				OnChange(func() { s.rulesTyped(d) }).OnFocusLeave(func() { s.saveRules(d) }).
				Key("rules").Label("Rules").
				Style(style.FontSize(sizeUI), style.LineHeight(lineHeight), style.Padding(composerPadFoot, padControl+2), style.Radius(radiusControl), style.Background(s.a.look.fill),
					style.PlaceholderColor(s.a.look.muted), style.Width(style.Fill))
			s.rulesNote(d)
		})
		s.fileRules(info)
	})
}

// fileRules builds the rules that are a file each: the Workspace's own, and
// then those of each folder it binds under the folder's name. Their rows are
// those of the Rules page with no ground, which here marks what is typed in, and
// stand at the edges of the view. The files of a place that are broken are named
// over its rules.
func (s *spaceState) fileRules(info *ui.Memo[contract.WorkspaceInfo]) {
	places := func() []string { return s.ruledPlaces(info.Get()) }
	some := func() bool { return len(places()) > 0 || s.a.rules.loadError.Get() != "" }
	ui.Column().Style(style.Margin(0, -rowEnd, 0, -rowStart), style.When(some, style.Margin(gapTight, -rowEnd, 0, -rowStart)), style.Gap(gapLoose)).Children(func() {
		s.a.pageProblems([]*ui.Signal[string]{s.a.rules.loadError, s.a.rules.problem}, func() []string { return nil })
		ui.For(places, func(dir string) string { return dir }, func(dir string) {
			ui.Column().Key("rules-of-" + dir).Children(func() {
				if dir != info.Peek().Dir {
					s.ruledFolder(dir)
				}
				s.brokenRules(dir)
				s.a.rules.ruleRows(dir)
			})
		})
	})
}

// ruledFolder builds the name of the folder dir over its rules.
func (s *spaceState) ruledFolder(dir string) {
	ui.Row().Style(style.Height(cardRow), style.Padding(0, rowEnd, 0, rowStart), style.Gap(gapLoose), style.Align(style.Center), style.TextColor(s.a.look.text2)).Children(func() {
		ui.Icon(iconFolder).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true))
		ui.Text(filepath.Base(dir)).Tooltip(s.a.short(dir)).Style(style.FontSize(sizeUI), style.SingleLine(true))
	})
}

// brokenRules builds what is wrong in the rule files of the place dir, in red,
// and tells the folder of each to a pointer that rests on it.
func (s *spaceState) brokenRules(dir string) {
	broken := func() []string { return brokenIn(s.a.rules.list.Get().Problems, dir) }
	ui.For(broken, func(problem string) string { return problem }, func(problem string) {
		full := fileProblem(problem)
		ui.Text(brokenLine(full, dir)).Tooltip(s.a.rules.shortIn(full)).
			Style(style.FontSize(sizeCaption), style.LineHeight(ruleLeading), style.TextColor(s.a.look.bad), style.MaxLines(keptRuleLines), style.Padding(gapTight/2, rowEnd, gapTight/2, rowStart))
	})
}

// brokenLine is a problem of the place dir as it stands under the name of that
// place: a file goes by its name alone, and the place itself by none.
func brokenLine(problem, dir string) string {
	if reason, whole := strings.CutPrefix(problem, dir+": "); whole {
		return sentence("The rules could not be read: " + reason)
	}
	return sentence(strings.ReplaceAll(strings.ReplaceAll(problem, filepath.Join(dir, rulesFolder)+"/", ""), dir+"/", ""))
}

// brokenIn are the problems that name the rule files of the place dir, the folder
// they are in, or dir itself as one that cannot be read, each once.
func brokenIn(problems []string, dir string) []string {
	var in []string
	for _, problem := range problems {
		// [IMPORTANT] The colon ends the name: a folder inside dir, or one whose
		// name only starts the same, is another place.
		ofPlace := strings.HasPrefix(problem, dir+": ") || namesPath(problem, filepath.Join(dir, filepath.Dir(rulesFolder)))
		if ofPlace && !slices.Contains(in, problem) {
			in = append(in, problem)
		}
	}
	return in
}

// namesPath reports whether text names path or something in it, and not another
// path that has the same letters in it.
func namesPath(text, path string) bool {
	before, after, found := strings.Cut(text, path)
	return found && (before == "" || strings.HasSuffix(before, " ")) && (after == "" || strings.ContainsAny(after[:1], "/: "))
}

// ruledPlaces are the places of the Workspace w that have rules, or files of
// rules that are broken: its own directory and the folders it binds.
func (s *spaceState) ruledPlaces(w contract.WorkspaceInfo) []string {
	places := []string{w.Dir}
	for _, f := range w.Folders {
		places = append(places, s.expand(f.Path))
	}
	list := s.a.rules.list.Get()
	ruled := rulePlaces(list.Rules)
	return slices.DeleteFunc(places, func(dir string) bool { return !slices.Contains(ruled, dir) && len(brokenIn(list.Problems, dir)) == 0 })
}

// rulesNote builds what stands under the rules: the conflict with its two
// answers, or the reason a save failed.
func (s *spaceState) rulesNote(d *rulesDraft) {
	ui.Show(d.conflict.Get, func() {
		ui.Row().Style(style.Gap(gapTight), style.Align(style.Center)).Children(func() {
			ui.Text("The rules were changed meanwhile.").Style(style.FontSize(sizeUI), style.TextColor(s.a.look.warn), style.SingleLine(true))
			s.a.textButton("use-new", "Use the new text", nil, nil).OnClick(func() { s.answerConflict(d, useFile) })
			s.a.textButton("keep-mine", "Keep mine", nil, nil).OnClick(func() { s.answerConflict(d, keepMine) })
		})
	})
	ui.Show(func() bool { return d.failed.Get() != "" }, func() {
		ui.Text(d.failed).Style(style.FontSize(sizeUI), style.TextColor(s.a.look.bad))
	})
}
