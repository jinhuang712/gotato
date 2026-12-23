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

// rulesSaid is what the Daemon says of the rules: those of every place, and
// which features are on, one of which lets the Agent suggest more.
type rulesSaid struct {
	contract.AtomicRuleList

	features contract.ExperimentalState
}

// everyRule reads both.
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

// keptRules is the rules of every place, and whether the Agent may suggest more.
type keptRules struct {
	*mirror[rulesSaid]

	// a is the App the rules are shown in.
	a *App
	// problem is what the last change could not do, and loadError why the rules
	// could not be read.
	problem, loadError *ui.Signal[string]
}

func newKeptRules(a *App) keptRules {
	k := keptRules{a: a, problem: ui.NewSignal(""), loadError: ui.NewSignal("")}
	k.mirror = newMirror(a.daemon, everyRule, saidIn(k.loadError, "Could not load the rules"))
	return k
}

// suggests reports whether the Agent may suggest rules. A binding that calls it
// follows the rules.
func (k *keptRules) suggests() bool { return k.Get().features.Flags.Remember }

// at is the rule whose file is at path, and none when the list lost it. A
// binding that calls it follows the list.
func (k *keptRules) at(path string) contract.AtomicRuleInfo {
	list := k.Get().Rules
	if i := slices.IndexFunc(list, func(r contract.AtomicRuleInfo) bool { return r.Path == path }); i >= 0 {
		return list[i]
	}
	return contract.AtomicRuleInfo{}
}

// none reports whether the Daemon listed the rules and there is none. A file that
// is broken may be one, and the page says so already.
func (k *keptRules) none() bool {
	said := k.Get()
	return k.heard() && len(said.Rules) == 0 && len(said.Problems) == 0
}

// refreshRules reads the rules again while the Rules page or the view of a
// Workspace shows them.
func (k *keptRules) refreshRules() {
	a := k.a
	page := a.panes.settingsShown.Peek() && a.panes.settingsPage.Peek() == pageRules
	if page || a.spaces.target.Peek().id != "" {
		k.reload()
	}
}

// turnRule turns the rule r on or off in its file.
func (k *keptRules) turnRule(r contract.AtomicRuleInfo, on bool) {
	set := contract.SetRuleEnabled{Scope: r.Layer, Enabled: &on}
	if r.Layer != contract.RuleScopeGlobal {
		set.Workspace = r.Source
	}
	k.turn(change[rulesSaid]{key: r.Path, show: func(said rulesSaid) rulesSaid {
		said.Rules = slices.Clone(said.Rules)
		for i := range said.Rules {
			if said.Rules[i].Path == r.Path {
				said.Rules[i].Enabled = on
			}
		}
		return said
	}, send: func(daemon Backend, ctx context.Context) error {
		_, err := daemon.SetRuleEnabled(ctx, r.Slug, set)
		return err
	}}, func(cv *conversation) bool {
		return set.Workspace == "" || k.a.spaces.givenRulesOf(cv, set.Workspace)
	})
}

// turnSuggest lets the Agent suggest rules, or not.
func (k *keptRules) turnSuggest(on bool) {
	k.turn(change[rulesSaid]{key: suggestSwitch, show: func(said rulesSaid) rulesSaid {
		said.features.Flags.Remember = on
		return said
	}, send: func(daemon Backend, ctx context.Context) error {
		_, err := daemon.SetExperimental(ctx, contract.SetExperimental{Remember: &on})
		return err
	}}, everyConversation)
}

// turn makes the change of a switch, which concerns the conversations for which
// holds is true. When the Daemon refuses it the page says why.
func (k *keptRules) turn(c change[rulesSaid], holds func(*conversation) bool) {
	k.problem.Set("")
	k.change(c, func(err error) {
		if err != nil {
			k.problem.Set(problemOf("The change could not be saved", err))
			return
		}
		k.a.convs.settingsChanged(holds)
	})
}
