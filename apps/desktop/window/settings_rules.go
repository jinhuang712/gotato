package window

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// iconEverywhere marks what holds in every project.
var iconEverywhere = icon(`<circle cx="8" cy="8" r="5.5"/><path d="M2.5 8h11M8 2.5c1.7 1.6 2.5 3.4 2.5 5.5S9.7 11.9 8 13.5C6.3 11.9 5.5 10.1 5.5 8S6.3 4.1 8 2.5z"/>`)

// The sizes of a rule's row on the Rules page, in points, and the most lines
// its text takes there.
const (
	keptRulePad    = 9
	keptRuleHeight = 42
	keptRuleLines  = 2
)

// rulesAsk is the way from the Rules page to the Agent, and rulesDraftText what
// it writes in a new conversation's composer.
const (
	rulesAsk       = "Add or change a rule with the agent"
	rulesDraftText = "Help me add, change or remove a rule with gotato rules. Ask me first what it should say and where it should hold: in every project, or in one folder."
)

// suggestSwitch is the key of the switch of suggested rules among the rules'
// own, which are the paths of their files.
const suggestSwitch = "suggest"

// keptRules is the rules of every place as the Daemon last listed them, and
// whether the Agent may suggest more. The list has no Rules, not even an empty
// slice, until the Daemon listed them once.
type keptRules struct {
	// a is the App the rules are shown in.
	a       *App
	list    *ui.Signal[contract.AtomicRuleList]
	suggest *ui.Signal[bool]
	// flawed is what is wrong in the file that says whether the Agent may.
	flawed *ui.Signal[[]string]
	// busy holds the switches whose change the Daemon has not answered.
	busy               *ui.Signal[map[string]bool]
	problem, loadError *ui.Signal[string]
	reading            uint64
}

func newKeptRules(a *App) keptRules {
	return keptRules{
		a:         a,
		list:      ui.NewSignalFunc(contract.AtomicRuleList{}, nil),
		suggest:   ui.NewSignal(false),
		flawed:    ui.NewSignalFunc([]string(nil), nil),
		busy:      ui.NewSignalFunc(map[string]bool{}, nil),
		problem:   ui.NewSignal(""),
		loadError: ui.NewSignal(""),
	}
}

// at is the rule whose file is at path, and none when the list lost it. A
// binding that calls it follows the list.
func (k *keptRules) at(path string) contract.AtomicRuleInfo {
	list := k.list.Get().Rules
	if i := slices.IndexFunc(list, func(r contract.AtomicRuleInfo) bool { return r.Path == path }); i >= 0 {
		return list[i]
	}
	return contract.AtomicRuleInfo{}
}

// mark turns the rule at path on or off in the list.
func (k *keptRules) mark(path string, on bool) {
	list := k.list.Peek().Rules
	for i := range list {
		if list[i].Path == path {
			list[i].Enabled = on
		}
	}
	k.list.Notify()
}

// none reports whether the Daemon listed the rules and there is none. A file that
// is broken may be one, and the page says so already.
func (k *keptRules) none() bool {
	list := k.list.Get()
	return list.Rules != nil && len(list.Rules) == 0 && len(list.Problems) == 0
}

// refreshRules reads the rules again while the Rules page or the view of a
// Workspace shows them.
func (a *App) refreshRules() {
	page := a.settingsShown.Peek() && a.settingsPage.Peek() == pageRules
	if page || a.spaces.target.Peek().id != "" {
		a.reloadRules()
	}
}

// reloadRules reads the rules of every place, and whether the Agent may
// suggest more.
func (a *App) reloadRules() {
	if a.cfg.Backend == nil {
		return
	}
	k := &a.rules
	k.reading++
	read := k.reading
	go func() {
		list, err := a.cfg.Backend.RulesEverywhere(a.ctx)
		var features contract.ExperimentalState
		if err == nil {
			features, err = a.cfg.Backend.Experimental(a.ctx)
		}
		a.cfg.Post(func() {
			// [CONCURRENCY] a read begun before a change can miss it, and the answer to the change reads again.
			if read != k.reading || len(k.busy.Peek()) > 0 {
				return
			}
			if err != nil {
				k.loadError.Set(problemOf("Could not load the rules", err))
				return
			}
			k.loadError.Set("")
			k.list.Set(list)
			k.suggest.Set(features.Flags.Remember)
			k.flawed.Set(features.Problems)
		})
	}()
}

// turnRule turns the rule r on or off in its file.
func (a *App) turnRule(r contract.AtomicRuleInfo, on bool) {
	change := contract.SetRuleEnabled{Scope: r.Layer, Enabled: &on}
	if r.Layer != contract.RuleScopeGlobal {
		change.Workspace = r.Source
	}
	a.rules.mark(r.Path, on)
	a.turn(r.Path, func(ctx context.Context) error {
		_, err := a.cfg.Backend.SetRuleEnabled(ctx, r.Slug, change)
		return err
	}, func() { a.rules.mark(r.Path, !on) }, func(cv *conversation) bool {
		return change.Workspace == "" || a.givenRulesOf(cv, change.Workspace)
	})
}

// turnSuggest lets the Agent suggest rules, or not.
func (a *App) turnSuggest(on bool) {
	a.rules.suggest.Set(on)
	a.turn(suggestSwitch, func(ctx context.Context) error {
		_, err := a.cfg.Backend.SetExperimental(ctx, contract.SetExperimental{Remember: &on})
		return err
	}, func() { a.rules.suggest.Set(!on) }, everyConversation)
}

// turn sends the change of the switch of a key, which shows already, and
// concerns the conversations for which holds is true. When the Daemon refuses
// it, undo turns the switch back and the page says why.
func (a *App) turn(key string, do func(context.Context) error, undo func(), holds func(*conversation) bool) {
	k := &a.rules
	k.problem.Set("")
	k.busy.Peek()[key] = true
	k.busy.Notify()
	go func() {
		err := do(a.ctx)
		a.cfg.Post(func() {
			delete(k.busy.Peek(), key)
			k.busy.Notify()
			if err != nil {
				undo()
				k.problem.Set(problemOf("The change could not be saved", err))
			} else {
				a.settingsChanged(holds)
			}
			a.reloadRules()
		})
	}()
}

// rulesPage builds the Rules page: what the Agent may do about rules, and then
// the rules of each place that has some.
func (a *App) rulesPage() {
	k := &a.rules
	a.pageTitle(pageRules)
	a.pageProblems([]*ui.Signal[string]{k.loadError, k.problem}, a.rulesProblems)
	ui.Column().Style(s.Margin(settingsRowInset, 0, 0, 0), s.Gap(settingsGroupGap)).Children(func() {
		a.plainBlock("rules-settings", func() {
			a.suggestRow()
			a.askButton("rules-ask", iconCompose, rulesAsk, func() {
				a.startNew()
				a.draft.Set(rulesDraftText)
			})
		})
		ui.Show(k.none, func() {
			a.settingsBlock("no-rules", func() {
				ui.Row().Style(s.Height(askRowHeight), s.Align(s.Center)).Children(func() {
					ui.Text("No rules yet").Style(s.FontSize(sizeUI), s.TextColor(a.look.text2))
				})
			})
		})
		ui.For(func() []string { return rulePlaces(k.list.Get().Rules) }, func(dir string) string { return dir }, a.placeRules)
	})
}

// rulesProblems are what is wrong in the files the page shows, each once.
func (a *App) rulesProblems() []string {
	var lines []string
	for _, problem := range slices.Concat(a.rules.flawed.Get(), a.rules.list.Get().Problems) {
		if line := a.shortIn(fileProblem(problem)); !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	return lines
}

// fileProblem is a problem of a file as the Daemon lists it, without the names
// of its own errors, and with the file named once, before what is wrong with it.
func fileProblem(problem string) string {
	parts := slices.DeleteFunc(strings.Split(problem, ": "), func(part string) bool { return part == "rules" || part == "invalid" })
	if len(parts) == 0 {
		return problem
	}
	text := strings.Join(parts, ": ")
	return text[strings.LastIndex(text, parts[0]):]
}

// shortIn is text with each path in it as short writes it.
func (a *App) shortIn(text string) string {
	words := strings.Split(text, " ")
	for i, word := range words {
		words[i] = a.short(word)
	}
	return strings.Join(words, " ")
}

// suggestRow builds the switch that lets the Agent suggest rules.
func (a *App) suggestRow() {
	ui.Row().Style(s.Padding(gapLoose, rowEnd, gapLoose, rowStart), s.Gap(rowGap), s.Align(s.Center), s.TextColor(a.look.text2)).Children(func() {
		a.askIcon(iconChat)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
				ui.Text("Suggest rules").Style(s.FontSize(sizeUI), s.TextColor(a.look.text), s.SingleLine(true))
				a.tag("Experimental", a.look.canvas, a.look.text2)
			})
			ui.Text("/remember turns what you said into rules, and each waits for your approval").Style(s.FontSize(sizeCaption))
		})
		a.turnSwitch(suggestSwitch, "Suggest rules", a.rules.suggest.Get, a.turnSuggest)
	})
}

// turnSwitch builds the switch of a key: it follows is, gives a turn of it to
// turn, and takes no other until the Daemon answered.
func (a *App) turnSwitch(key, label string, is func() bool, turn func(on bool)) {
	on := ui.NewSignal(ui.Untrack(is))
	ui.Watch(is, func(v, _ bool) { on.Set(v) })
	ui.Watch(on.Get, func(v, _ bool) {
		if v != ui.Untrack(is) {
			turn(v)
		}
	})
	a.onOff("turn-"+key, on, label).Disabled(func() bool { return a.rules.busy.Get()[key] })
}

// rulePlaces are the places of rules, each once and in the order of its first
// rule: the folder they belong to, and "" for those of every project.
func rulePlaces(list []contract.AtomicRuleInfo) []string {
	var places []string
	for _, r := range list {
		if dir := placeOfRule(r); !slices.Contains(places, dir) {
			places = append(places, dir)
		}
	}
	return places
}

func placeOfRule(r contract.AtomicRuleInfo) string {
	if r.Layer == contract.RuleScopeGlobal {
		return ""
	}
	return r.Source
}

// placeHead is what stands over the rules of a place.
type placeHead struct {
	icon       *ui.SVG
	name, near string
}

// headOf is the head of the place dir. A binding that calls it follows the
// Workspaces and the places.
func (a *App) headOf(dir string) placeHead {
	if dir == "" {
		return placeHead{icon: iconEverywhere, name: "Every project"}
	}
	return placeHead{a.placeIcon(dir), a.placeNameOf(dir), a.nearOf(dir)}
}

// placeRules builds the rules of the place dir under its name.
func (a *App) placeRules(dir string) {
	ui.Column().Style(s.Gap(partHeadGap)).Children(func() {
		ui.DynamicOn(func() placeHead { return a.headOf(dir) }, func(h placeHead) {
			a.partHeadRow(h.icon, h.name, func() {
				if h.near != "" {
					ui.Text("in "+h.near).Tooltip(dir).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true))
				}
			})
		})
		a.plainBlock("rules-of-"+dir, func() { a.ruleRows(dir) })
	})
}

// ruleRows builds the rules of the place dir, a row each.
func (a *App) ruleRows(dir string) {
	ui.For(func() []string { return ruleFiles(a.rules.list.Get().Rules, dir) }, func(path string) string { return path }, a.keptRule)
}

// nearOf is the name of the folder that holds the place dir, when another
// place with rules has the same name, and "" otherwise.
func (a *App) nearOf(dir string) string {
	if _, named := a.spaceByDir(dir); named {
		return ""
	}
	var groups []*folderGroup
	for _, place := range rulePlaces(a.rules.list.Get().Rules) {
		if _, named := a.spaceByDir(place); !named {
			groups = append(groups, &folderGroup{dir: place})
		}
	}
	return folderNames(groups, a.cfg.Home)[dir].near
}

// ruleFiles are the files of the rules of the place dir.
func ruleFiles(list []contract.AtomicRuleInfo, dir string) []string {
	var files []string
	for _, r := range list {
		if placeOfRule(r) == dir {
			files = append(files, r.Path)
		}
	}
	return files
}

// keptRule builds the row of the rule whose file is at path: what it says and
// for which files, which a click opens, and its switch.
func (a *App) keptRule(path string) {
	rule := func() contract.AtomicRuleInfo { return a.rules.at(path) }
	says := func() string { return ruleWords(rule().Body) }
	files := func() string { return capitalized(filesOf(rule().Paths)) }
	off := func() bool { return !rule().Enabled }
	ui.Row().Group().Style(s.Padding(0, rowEnd, 0, 0), s.MinHeight(keptRuleHeight), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
		text := ui.Row()
		opens := a.opensRule(path)
		if opens {
			text = ui.ButtonBase().Label(says).Tooltip("Open " + filepath.Base(path)).OnClick(func() { a.cfg.OpenPath(path) })
		}
		text.Key("text").Style(s.Grow(1), s.MinWidth(0), s.Padding(keptRulePad, 0, keptRulePad, rowStart), s.Gap(rowGap), s.Justify(s.Start), s.Align(s.Center), s.TextColor(a.look.text), s.When(off, s.TextColor(a.look.muted))).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(says).Style(s.FontSize(sizeUI), s.LineHeight(ruleLeading), s.MaxLines(keptRuleLines))
				ui.Show(func() bool { return files() != "" }, func() {
					ui.Text(files).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.When(off, s.TextColor(a.look.muted)), s.SingleLine(true))
				})
			})
			if opens {
				ui.Icon(menuLaunch).Style(s.Width(iconSize-2), s.Height(iconSize-2), s.NoShrink(true), s.TextColor(a.look.text2), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
			}
		})
		a.turnSwitch(path, ui.Untrack(says), func() bool { return rule().Enabled }, func(on bool) { a.turnRule(a.rules.at(path), on) })
	})
}
