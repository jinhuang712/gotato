package window

import (
	"context"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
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
func (k *keptRules) refreshRules() {
	a := k.a
	page := a.panes.settingsShown.Peek() && a.panes.settingsPage.Peek() == pageRules
	if page || a.spaces.target.Peek().id != "" {
		k.reloadRules()
	}
}

// reloadRules reads the rules of every place, and whether the Agent may
// suggest more.
func (k *keptRules) reloadRules() {
	a := k.a
	k.reading++
	read := k.reading
	fetch(a.daemon, everyRule(), func(said rulesSaid, err error) {
		// [CONCURRENCY] a read begun before a change can miss it, and the answer to the change reads again.
		if read != k.reading || len(k.busy.Peek()) > 0 {
			return
		}
		if err != nil {
			k.loadError.Set(problemOf("Could not load the rules", err))
			return
		}
		k.loadError.Set("")
		k.list.Set(said.AtomicRuleList)
		k.suggest.Set(said.features.Flags.Remember)
		k.flawed.Set(said.features.Problems)
	})
}

// rulesSaid is what the Daemon said of the rules: those of every place, and
// which features are on, one of which lets the Agent suggest more.
type rulesSaid struct {
	contract.AtomicRuleList

	features contract.ExperimentalState
}

// everyRule reads the rules of every place, and which features are on.
func everyRule() daemonCall[rulesSaid] {
	return func(daemon Backend, ctx context.Context) (rulesSaid, error) {
		list, err := daemon.RulesEverywhere(ctx)
		if err != nil {
			return rulesSaid{}, err
		}
		features, err := daemon.Experimental(ctx)
		return rulesSaid{list, features}, err
	}
}

// turnRule turns the rule r on or off in its file.
func (k *keptRules) turnRule(r contract.AtomicRuleInfo, on bool) {
	change := contract.SetRuleEnabled{Scope: r.Layer, Enabled: &on}
	if r.Layer != contract.RuleScopeGlobal {
		change.Workspace = r.Source
	}
	k.mark(r.Path, on)
	k.turn(r.Path, func(daemon Backend, ctx context.Context) error {
		_, err := daemon.SetRuleEnabled(ctx, r.Slug, change)
		return err
	}, func() { k.mark(r.Path, !on) }, func(cv *conversation) bool {
		return change.Workspace == "" || k.a.spaces.givenRulesOf(cv, change.Workspace)
	})
}

// turnSuggest lets the Agent suggest rules, or not.
func (k *keptRules) turnSuggest(on bool) {
	k.suggest.Set(on)
	k.turn(suggestSwitch, func(daemon Backend, ctx context.Context) error {
		_, err := daemon.SetExperimental(ctx, contract.SetExperimental{Remember: &on})
		return err
	}, func() { k.suggest.Set(!on) }, everyConversation)
}

// turn sends the change of the switch of a key, which shows already, and
// concerns the conversations for which holds is true. When the Daemon refuses
// it, undo turns the switch back and the page says why.
func (k *keptRules) turn(key string, do func(daemon Backend, ctx context.Context) error, undo func(), holds func(*conversation) bool) {
	a := k.a
	k.problem.Set("")
	k.busy.Peek()[key] = true
	k.busy.Notify()
	tell(a.daemon, do, func(err error) {
		delete(k.busy.Peek(), key)
		k.busy.Notify()
		if err != nil {
			undo()
			k.problem.Set(problemOf("The change could not be saved", err))
		} else {
			a.convs.settingsChanged(holds)
		}
		k.reloadRules()
	})
}
