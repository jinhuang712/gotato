package window

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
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

// codeConflict is the code of the Daemon's refusal of a change of the rules
// that started from a text the file no longer holds.
const codeConflict = "conflict"

// rulesDraft is the text of the rules of one Workspace as the person edits it.
// text is what the field holds, and saved the text the file is known to hold:
// the next save starts from it.
type rulesDraft struct {
	id    string
	text  *ui.Signal[string]
	saved string
	// saving says a save of the text sent is on its way, and stop cancels the
	// pause that ends in a save, when one runs.
	saving bool
	sent   string
	stop   func()
	// clock runs the pause.
	clock *ui.Context
	// conflict says the file was changed meanwhile and the person has not
	// said which text wins, and failed is why the last save did not go.
	conflict *ui.Signal[bool]
	failed   *ui.Signal[string]
}

// draftOf returns the draft of a Workspace's rules, made from the file's
// text the first time.
func (a *App) draftOf(w contract.WorkspaceInfo) *rulesDraft {
	d := a.spaces.rules[w.ID]
	if d == nil {
		d = &rulesDraft{id: w.ID, text: ui.NewSignal(w.Rules), saved: w.Rules, conflict: ui.NewSignal(false), failed: ui.NewSignal("")}
		a.spaces.rules[w.ID] = d
	}
	return d
}

// dirty says the field holds what the file does not.
func (d *rulesDraft) dirty() bool { return d.text.Peek() != d.saved }

// read takes the file's text as the Daemon listed it: the field follows it
// unless the person typed what is not saved, or a save is on its way.
func (d *rulesDraft) read(file string) {
	switch {
	case d.saving:
	case !d.dirty():
		d.text.Set(file)
		d.saved = file
	case d.text.Peek() == file:
		d.saved = file
	}
}

// rulesTyped arms the pause that ends in a save: the rules are saved once the
// person stopped typing for rulesPause.
func (a *App) rulesTyped(d *rulesDraft) {
	d.cancelPause()
	if d.conflict.Peek() || d.clock == nil {
		return
	}
	d.stop = d.clock.After(rulesPause, func() {
		d.stop = nil
		a.saveRules(d)
	})
}

// cancelPause drops the pause that was to end in a save.
func (d *rulesDraft) cancelPause() {
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
}

// saveRules sends the rules to the Daemon, from the text the last save left
// in the file. One save goes at a time, and none while a conflict waits for
// the person's answer.
func (a *App) saveRules(d *rulesDraft) {
	d.cancelPause()
	text := d.text.Peek()
	if d.saving || d.conflict.Peek() || text == d.saved || a.cfg.Backend == nil {
		return
	}
	d.saving, d.sent = true, text
	change := contract.ChangeWorkspace{Rules: &contract.ChangeRules{From: d.saved, Text: text}}
	go func() {
		w, err := a.cfg.Backend.ChangeWorkspace(a.ctx, d.id, change)
		a.cfg.Post(func() { a.rulesSaved(d, text, w, err) })
	}()
}

// closeWait is the longest that closing the window waits for the Daemon to
// save the rules.
const closeWait = 2 * time.Second

// keepRules saves the rules of every Workspace that the pause or a save under
// way has not saved yet, and waits for it, as the window closes.
func (a *App) keepRules() {
	if a.cfg.Backend == nil {
		return
	}
	// [LIVENESS] a Daemon that does not answer cannot keep the window from closing.
	ctx, cancel := context.WithTimeout(a.ctx, closeWait)
	defer cancel()
	for _, d := range a.spaces.rules {
		d.cancelPause()
		if !d.dirty() || d.conflict.Peek() {
			continue
		}
		change := &contract.ChangeRules{From: d.saved, Text: d.text.Peek()}
		_, err := a.cfg.Backend.ChangeWorkspace(ctx, d.id, contract.ChangeWorkspace{Rules: change})
		if d.saving && client.IsCode(err, codeConflict) {
			// The save under way reached the file first.
			change.From = d.sent
			_, err = a.cfg.Backend.ChangeWorkspace(ctx, d.id, contract.ChangeWorkspace{Rules: change})
		}
		if err == nil {
			d.saved = change.Text
		}
	}
}

// rulesSaved takes the Daemon's answer to a save of text. A save of rules
// that typing went on past follows at once when no pause waits to send them.
func (a *App) rulesSaved(d *rulesDraft, text string, w contract.WorkspaceInfo, err error) {
	d.saving = false
	switch {
	case err == nil:
		d.saved = text
		d.failed.Set("")
		a.replaceSpace(w)
		if d.dirty() && d.stop == nil {
			a.saveRules(d)
		}
	case client.IsCode(err, codeConflict):
		d.conflict.Set(true)
	default:
		d.failed.Set(sentence("The rules were not saved: " + reasonOf(err)))
	}
}

// rulesAnswer is the person's answer to a conflict of the rules.
type rulesAnswer int

const (
	// useFile drops the person's text for the file's.
	useFile rulesAnswer = iota
	// keepMine writes the person's text over the file's.
	keepMine
)

// answerConflict ends a conflict of the rules. The file's text is read again
// first, since the Agent may have changed it once more.
func (a *App) answerConflict(d *rulesDraft, answer rulesAnswer) {
	if a.cfg.Backend == nil {
		return
	}
	go func() {
		list, err := a.cfg.Backend.Workspaces(a.ctx)
		a.cfg.Post(func() {
			if err != nil {
				d.failed.Set(sentence("The rules could not be read: " + reasonOf(err)))
				return
			}
			a.settleConflict(d, list, answer)
		})
	}()
}

// settleConflict applies the person's answer to a conflict, given the list
// the Daemon gave after it.
func (a *App) settleConflict(d *rulesDraft, list contract.WorkspaceList, answer rulesAnswer) {
	a.spaces.gen++
	a.setSpaces(list)
	file := ""
	for _, w := range list.Workspaces {
		if w.ID == d.id {
			file = w.Rules
		}
	}
	d.conflict.Set(false)
	d.failed.Set("")
	d.saved = file
	if answer == useFile {
		d.text.Set(file)
		return
	}
	a.saveRules(d)
}

// rulesSection builds the rules of a Workspace: the field, and under it the
// line that says why they are not saved, when something is wrong. The rules
// are saved while the person types, as the field loses the focus and as the
// view closes.
func (a *App) rulesSection(id string, info *ui.Memo[contract.WorkspaceInfo]) {
	w, _ := a.spaceByID(id)
	d := a.draftOf(w)
	d.clock = ui.Current()
	ui.OnCleanup(func() { a.saveRules(d) })
	a.section("Rules", func() {
		ui.Column().Style(s.Gap(gapTight)).Children(func() {
			ui.TextAreaBase(d.text).Lines(rulesLines, rulesMaxLines).Placeholder("What should every conversation here know or do?").
				OnChange(func() { a.rulesTyped(d) }).OnFocusLeave(func() { a.saveRules(d) }).
				Key("rules").Label("Rules").
				Style(s.FontSize(sizeUI), s.LineHeight(lineHeight), s.Padding(composerPadFoot, padControl+2), s.Radius(radiusControl), s.Background(a.look.fill),
					s.PlaceholderColor(a.look.muted), s.Width(s.Fill))
			a.rulesNote(d)
		})
		a.spaceRules(info)
	})
}

// spaceRules builds the rules that are a file each: the Workspace's own, and
// then those of each folder it binds under the folder's name. Their rows are
// those of the Rules page with no ground, which here marks what is typed in, and
// stand at the edges of the view. The files of a place that are broken are named
// over its rules.
func (a *App) spaceRules(info *ui.Memo[contract.WorkspaceInfo]) {
	places := func() []string { return a.ruledPlaces(info.Get()) }
	some := func() bool { return len(places()) > 0 || a.rules.loadError.Get() != "" }
	ui.Column().Style(s.Margin(0, -rowEnd, 0, -rowStart), s.When(some, s.Margin(gapTight, -rowEnd, 0, -rowStart)), s.Gap(gapLoose)).Children(func() {
		a.pageProblems([]*ui.Signal[string]{a.rules.loadError, a.rules.problem}, func() []string { return nil })
		ui.For(places, func(dir string) string { return dir }, func(dir string) {
			ui.Column().Key("rules-of-" + dir).Children(func() {
				if dir != info.Peek().Dir {
					a.ruledFolder(dir)
				}
				a.brokenRules(dir)
				a.ruleRows(dir)
			})
		})
	})
}

// ruledFolder builds the name of the folder dir over its rules.
func (a *App) ruledFolder(dir string) {
	ui.Row().Style(s.Height(cardRow), s.Padding(0, rowEnd, 0, rowStart), s.Gap(gapLoose), s.Align(s.Center), s.TextColor(a.look.text2)).Children(func() {
		ui.Icon(iconFolder).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
		ui.Text(filepath.Base(dir)).Tooltip(a.short(dir)).Style(s.FontSize(sizeUI), s.SingleLine(true))
	})
}

// brokenRules builds what is wrong in the rule files of the place dir, in red,
// and tells the folder of each to a pointer that rests on it.
func (a *App) brokenRules(dir string) {
	broken := func() []string { return brokenIn(a.rules.list.Get().Problems, dir) }
	ui.For(broken, func(problem string) string { return problem }, func(problem string) {
		full := fileProblem(problem)
		ui.Text(brokenLine(full, dir)).Tooltip(a.shortIn(full)).
			Style(s.FontSize(sizeCaption), s.LineHeight(ruleLeading), s.TextColor(a.look.bad), s.MaxLines(keptRuleLines), s.Padding(gapTight/2, rowEnd, gapTight/2, rowStart))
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
func (a *App) ruledPlaces(w contract.WorkspaceInfo) []string {
	places := []string{w.Dir}
	for _, f := range w.Folders {
		places = append(places, a.expand(f.Path))
	}
	list := a.rules.list.Get()
	ruled := rulePlaces(list.Rules)
	return slices.DeleteFunc(places, func(dir string) bool { return !slices.Contains(ruled, dir) && len(brokenIn(list.Problems, dir)) == 0 })
}

// rulesNote builds what stands under the rules: the conflict with its two
// answers, or the reason a save failed.
func (a *App) rulesNote(d *rulesDraft) {
	ui.Show(d.conflict.Get, func() {
		ui.Row().Style(s.Gap(gapTight), s.Align(s.Center)).Children(func() {
			ui.Text("The rules were changed meanwhile.").Style(s.FontSize(sizeUI), s.TextColor(a.look.warn), s.SingleLine(true))
			a.textButton("use-new", "Use the new text", nil, nil).OnClick(func() { a.answerConflict(d, useFile) })
			a.textButton("keep-mine", "Keep mine", nil, nil).OnClick(func() { a.answerConflict(d, keepMine) })
		})
	})
	ui.Show(func() bool { return d.failed.Get() != "" }, func() {
		ui.Text(d.failed).Style(s.FontSize(sizeUI), s.TextColor(a.look.bad))
	})
}
