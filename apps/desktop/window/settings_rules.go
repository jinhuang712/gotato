package window

import (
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

// rulesPage builds the Rules page: what the Agent may do about rules, and then
// the rules of each place that has some.
func (k *keptRules) rulesPage() {
	a := k.a
	a.pageTitle(pageRules)
	a.pageProblems([]*ui.Signal[string]{k.loadError, k.problem}, k.rulesProblems)
	ui.Column().Style(s.Margin(settingsRowInset, 0, 0, 0), s.Gap(settingsGroupGap)).Children(func() {
		a.plainBlock("rules-settings", func() {
			k.suggestRow()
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
		ui.For(func() []string { return rulePlaces(k.list.Get().Rules) }, func(dir string) string { return dir }, k.placeRules)
	})
}

// rulesProblems are what is wrong in the files the page shows, each once.
func (k *keptRules) rulesProblems() []string {
	var lines []string
	for _, problem := range slices.Concat(k.flawed.Get(), k.list.Get().Problems) {
		if line := k.shortIn(fileProblem(problem)); !slices.Contains(lines, line) {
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
func (k *keptRules) shortIn(text string) string {
	words := strings.Split(text, " ")
	for i, word := range words {
		words[i] = k.a.short(word)
	}
	return strings.Join(words, " ")
}

// suggestRow builds the switch that lets the Agent suggest rules.
func (k *keptRules) suggestRow() {
	a := k.a
	ui.Row().Style(s.Padding(gapLoose, rowEnd, gapLoose, rowStart), s.Gap(rowGap), s.Align(s.Center), s.TextColor(a.look.text2)).Children(func() {
		a.askIcon(iconChat)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
				ui.Text("Suggest rules").Style(s.FontSize(sizeUI), s.TextColor(a.look.text), s.SingleLine(true))
				a.tag("Experimental", a.look.canvas, a.look.text2)
			})
			ui.Text("/remember turns what you said into rules, and each waits for your approval").Style(s.FontSize(sizeCaption))
		})
		k.turnSwitch(suggestSwitch, "Suggest rules", k.suggest.Get, k.turnSuggest)
	})
}

// turnSwitch builds the switch of a key: it follows is, gives a turn of it to
// turn, and takes no other until the Daemon answered.
func (k *keptRules) turnSwitch(key, label string, is func() bool, turn func(on bool)) {
	on := ui.NewSignal(ui.Untrack(is))
	ui.Watch(is, func(v, _ bool) { on.Set(v) })
	ui.Watch(on.Get, func(v, _ bool) {
		if v != ui.Untrack(is) {
			turn(v)
		}
	})
	k.a.onOff("turn-"+key, on, label).Disabled(func() bool { return k.busy.Get()[key] })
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
func (k *keptRules) headOf(dir string) placeHead {
	if dir == "" {
		return placeHead{icon: iconEverywhere, name: "Every project"}
	}
	return placeHead{k.a.spaces.placeIcon(dir), k.a.spaces.placeNameOf(dir), k.nearOf(dir)}
}

// placeRules builds the rules of the place dir under its name.
func (k *keptRules) placeRules(dir string) {
	a := k.a
	ui.Column().Style(s.Gap(partHeadGap)).Children(func() {
		ui.DynamicOn(func() placeHead { return k.headOf(dir) }, func(h placeHead) {
			a.partHeadRow(h.icon, h.name, func() {
				if h.near != "" {
					ui.Text("in "+h.near).Tooltip(dir).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true))
				}
			})
		})
		a.plainBlock("rules-of-"+dir, func() { k.ruleRows(dir) })
	})
}

// ruleRows builds the rules of the place dir, a row each.
func (k *keptRules) ruleRows(dir string) {
	ui.For(func() []string { return ruleFiles(k.list.Get().Rules, dir) }, func(path string) string { return path }, k.keptRule)
}

// nearOf is the name of the folder that holds the place dir, when another
// place with rules has the same name, and "" otherwise.
func (k *keptRules) nearOf(dir string) string {
	a := k.a
	if _, named := a.spaces.byDir(dir); named {
		return ""
	}
	var groups []*folderGroup
	for _, place := range rulePlaces(k.list.Get().Rules) {
		if _, named := a.spaces.byDir(place); !named {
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
func (k *keptRules) keptRule(path string) {
	a := k.a
	rule := func() contract.AtomicRuleInfo { return k.at(path) }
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
		k.turnSwitch(path, ui.Untrack(says), func() bool { return rule().Enabled }, func(on bool) { k.turnRule(k.at(path), on) })
	})
}
