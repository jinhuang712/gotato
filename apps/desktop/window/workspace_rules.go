package window

import (
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The rules field shows rulesLines lines at least, and grows to rulesMaxLines
// before it scrolls.
const (
	rulesLines    = 5
	rulesMaxLines = 40
)

// rulesFolder is where a place keeps its rules, a file each.
const rulesFolder = contract.FolderSettingsDir + "/" + contract.RulesDir

// rulesSection builds the rules of a Workspace: the field, and under it the
// line that says why they are not saved, when something is wrong. The rules
// are saved while the person types, as the field loses the focus and as the
// view closes.
func (s *spaceState) rulesSection(id string, info *ui.Memo[contract.WorkspaceInfo]) {
	w, _ := s.byID(id)
	d := s.draftOf(w)
	d.clock = ui.Current()
	ui.OnCleanup(d.save)
	if d.dirty() {
		d.typed()
	}
	section("Rules", func() {
		ui.Column().Style(style.Gap(gapTight)).Children(func() {
			ui.TextAreaBase(d.text).Lines(rulesLines, rulesMaxLines).Placeholder("What should every conversation here know or do?").
				OnChange(d.typed).OnFocusLeave(d.save).
				Key("rules").Label("Rules").
				Style(style.FontSize(sizeUI), style.LineHeight(lineHeight), style.Padding(composerPadFoot, padControl+2), style.Radius(radiusControl), style.Background(colors.fill),
					style.PlaceholderColor(colors.muted), style.Width(style.Fill))
			rulesNote(d)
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
	places := func() []contract.WorkspaceFolder { return s.ruledPlaces(info.Get()) }
	some := func() bool { return len(places()) > 0 || s.a.rules.loadError.Get() != "" }
	f := s.a.newForm()
	ui.Column().Style(style.Margin(0, -rowEnd, 0, -rowStart), style.When(some, style.Margin(gapTight, -rowEnd, 0, -rowStart)), style.Gap(gapLoose)).Children(func() {
		pageProblems([]*ui.Signal[string]{s.a.rules.loadError, f.problem}, func() []contract.Problem { return nil })
		ui.For(places, func(place contract.WorkspaceFolder) string { return place.Dir }, func(place contract.WorkspaceFolder) {
			dir := place.Dir
			ui.Column().Key("rules-of-" + dir).Children(func() {
				if dir != info.Peek().Dir {
					s.ruledFolder(s.expand(place.Path))
				}
				s.brokenRules(dir)
				s.a.rules.ruleRows(dir, f)
			})
		})
	})
}

// ruledFolder builds the name of a folder over its rules. dir is its path as
// the person wrote it, in full.
func (s *spaceState) ruledFolder(dir string) {
	ui.Row().Style(style.Height(cardRow), style.Padding(0, rowEnd, 0, rowStart), style.Gap(gapLoose), style.Align(style.Center), style.TextColor(colors.text2)).Children(func() {
		ui.Icon(iconFolder).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true))
		ui.Text(filepath.Base(dir)).Tooltip(s.a.short(dir)).Style(style.FontSize(sizeUI), style.SingleLine(true))
	})
}

// brokenRules builds what is wrong in the rule files of the place dir, in red,
// and tells the folder of each to a pointer that rests on it.
func (s *spaceState) brokenRules(dir string) {
	broken := func() []contract.Problem { return brokenIn(s.a.rules.Get().Problems, dir) }
	ui.For(broken, contract.Problem.String, func(problem contract.Problem) {
		whole := contract.Problem{Path: s.a.short(problem.Path), Why: problem.Why}
		ui.Text(brokenLine(problem, dir)).Tooltip(whole.String()).
			Style(style.FontSize(sizeCaption), style.LineHeight(leading), style.TextColor(colors.bad), style.MaxLines(keptRuleLines), style.Padding(gapTight/2, rowEnd, gapTight/2, rowStart))
	})
}

// brokenLine is a problem of the place dir as it stands under the name of that
// place: a file goes by its name alone, and the place itself by none.
func brokenLine(problem contract.Problem, dir string) string {
	if problem.Path == dir {
		return sentence("The rules could not be read: " + problem.Why)
	}
	return sentence(problemUnder(problemUnder(problem, filepath.Join(dir, rulesFolder)), dir).String())
}

// problemUnder is problem with its path as it is from the folder dir, when it is
// one of something in dir.
func problemUnder(problem contract.Problem, dir string) contract.Problem {
	if rest, in := pathIn(dir, problem.Path); in && rest != "." {
		problem.Path = rest
	}
	return problem
}

// pathIn is the way from the folder dir to path, and false when path is neither
// dir nor in it.
func pathIn(dir, path string) (string, bool) {
	rest, err := filepath.Rel(dir, path)
	return rest, err == nil && filepath.IsLocal(rest)
}

// brokenIn are the problems of the rule files of the place dir, of the folder they
// are in, or of dir itself as one that cannot be read, each once.
func brokenIn(problems []contract.Problem, dir string) []contract.Problem {
	var in []contract.Problem
	for _, problem := range problems {
		_, ofRules := pathIn(filepath.Join(dir, contract.FolderSettingsDir), problem.Path)
		if (ofRules || problem.Path == dir) && !slices.Contains(in, problem) {
			in = append(in, problem)
		}
	}
	return in
}

// ruledPlaces are the places of the Workspace w that have rules, or files of
// rules that are broken: its own directory and the folders it binds. A folder
// that is still being added has no place until the Daemon says where it leads,
// and the rules that name no place are those of every project.
func (s *spaceState) ruledPlaces(w contract.WorkspaceInfo) []contract.WorkspaceFolder {
	places := append([]contract.WorkspaceFolder{{Path: w.Dir, Dir: w.Dir}}, w.Folders...)
	list := s.a.rules.Get()
	ruled := rulePlaces(list.Rules)
	return slices.DeleteFunc(places, func(place contract.WorkspaceFolder) bool {
		return place.Dir == "" || !slices.Contains(ruled, place.Dir) && len(brokenIn(list.Problems, place.Dir)) == 0
	})
}

// rulesNote builds what stands under the rules: the conflict with its two
// answers, or the reason a save failed.
func rulesNote(d *rulesDraft) {
	ui.Show(d.conflict.Get, func() {
		ui.Row().Style(style.Gap(gapTight), style.Align(style.Center)).Children(func() {
			ui.Text("The rules were changed meanwhile.").Style(style.FontSize(sizeUI), style.TextColor(colors.warn), style.SingleLine(true))
			textButton("use-new", "Use the new text", nil, nil).OnClick(func() { d.resolve(useFile) })
			textButton("keep-mine", "Keep mine", nil, nil).OnClick(func() { d.resolve(keepMine) })
		})
	})
	ui.Show(func() bool { return d.failed.Get() != "" }, func() {
		ui.Text(d.failed).Style(style.FontSize(sizeUI), style.TextColor(colors.bad))
	})
}
