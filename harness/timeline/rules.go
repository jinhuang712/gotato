package timeline

import (
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// RuleState says what became of a Rule since the reply before.
type RuleState string

// The states of a Rule.
const (
	// RuleHeld is a Rule the reply before was given too, and every Rule of the
	// first reply.
	RuleHeld RuleState = ""
	// RuleNew is a Rule the reply before was not given.
	RuleNew RuleState = "new"
	// RuleChanged is a Rule whose text or files are others than before.
	RuleChanged RuleState = "changed"
	// RuleDropped is a Rule that was removed or turned off, and holds no more.
	RuleDropped RuleState = "dropped"
	// RuleLeft is a Rule of the folder the Session worked in before.
	RuleLeft RuleState = "left"
)

// Rule is something the person told the model to keep to, in a file: one rule,
// or a whole file of instructions such as AGENTS.md.
type Rule struct {
	// Slug names a rule, and is empty for a file of instructions.
	Slug string
	// Layer says where the Rule holds: contract.RuleScopeGlobal for every
	// Session, and another word for the folder it is kept in.
	Layer string
	// Path is its file.
	Path string
	// Paths are the globs of the files it holds for, none for a Rule that
	// always holds.
	Paths []string
	Text  string
	State RuleState

	// at is the number of the Event that gave it.
	at uint64
	// closed says a compaction took it out of the Context.
	closed bool
}

// Place is where a Session works.
type Place struct {
	// Folder is a folder's path, empty for a Session that works in none.
	Folder string
	// Name is the name of a named Workspace, whose settings Folder holds.
	Name string
}

// given is what the model was given beside the conversation, as it stood at
// the Event number.
type given struct {
	number uint64
	rules  []Rule
	// out are the rules a compaction took out of the Context.
	out []Rule
	// place is where the Session works, nil while nothing said so.
	place *Place
}

// ruleWatch follows what the model is given beside the conversation, and what
// of it changed since the reply before.
type ruleWatch struct {
	// given is what the model was last given.
	given given
	// asked is the person's last message. shown says the model made an Item
	// since, and repliedBefore that it made one before that message.
	asked                *Item
	shown, repliedBefore bool
}

// byModel notes that the model made item, and what it was given for it.
func (w *ruleWatch) byModel(item *Item) {
	item.Rules = w.given.rules
	w.shown = true
}

// ruleNotice folds in a notice that gives the model its rules or says where
// it works. It reports whether kind is of one.
func (s *State) ruleNotice(kind, text string) bool {
	if !s.rules.notice(kind, text, s.head) {
		return false
	}
	s.past.given = append(s.past.given, s.rules.given)
	return true
}

// notice folds in the notice of the Event number, as ruleNotice says.
func (w *ruleWatch) notice(kind, text string, number uint64) bool {
	next := given{number: number, rules: slices.Clone(w.given.rules), out: slices.Clone(w.given.out), place: w.given.place}
	switch kind {
	case contract.LetterWorkspaceContext:
		w.moveTo(&next, text)
		if rules, _ := rulesIn(text); !contract.IsWorkspaceDelta(text) {
			w.giveAll(&next, rules)
		}
	case contract.LetterRulesActivated:
		rules, _ := rulesIn(text)
		w.give(&next, rules)
	case contract.LetterRulesChanged:
		rules, rest := rulesIn(text)
		for _, key := range contract.RemovedRuleKeys(text) {
			w.drop(&next, next.withKey(key))
		}
		for _, path := range contract.RemovedInstructions(rest) {
			w.drop(&next, next.withPath(path))
		}
		w.give(&next, rules)
	default:
		return false
	}
	w.given = next
	return true
}

// moveTo notes the place text names, on the person's last message when it is
// another than before.
func (w *ruleWatch) moveTo(g *given, text string) {
	folder, name, ok := contract.PlaceIn(text)
	if !ok {
		return
	}
	place := &Place{Folder: folder, Name: name}
	if g.place != nil && g.place.Folder != place.Folder && w.asked != nil {
		w.asked.Moved = place
	}
	g.place = place
}

// giveAll gives rules, which are all that always hold now: another that did is
// dropped.
func (w *ruleWatch) giveAll(g *given, rules []Rule) {
	for i, old := range slices.Backward(g.rules) {
		if len(old.Paths) == 0 && !slices.ContainsFunc(rules, old.same) {
			w.drop(g, i)
		}
	}
	w.give(g, rules)
}

// give adds rules, or puts them in the place of what they were before.
func (w *ruleWatch) give(g *given, rules []Rule) {
	for _, r := range rules {
		r.at = g.number
		if r.Layer == "" {
			r.Layer = layerOf(r.Path, g.place)
		}
		if i := slices.IndexFunc(g.rules, r.same); i >= 0 {
			r.State = w.since(g.rules[i], r)
			g.rules[i] = r
			continue
		}
		switch i := slices.IndexFunc(g.out, r.same); {
		case i >= 0:
			r.State = w.since(g.out[i], r)
			g.out = slices.Delete(g.out, i, i+1)
		case w.repliedBefore:
			r.State = RuleNew
		}
		g.rules = append(g.rules, r)
	}
}

// since says what became of old, which reads as r now.
func (w *ruleWatch) since(old, r Rule) RuleState {
	switch {
	case !w.repliedBefore:
		return RuleHeld
	case old.State == RuleNew:
		return RuleNew
	case old.Text != r.Text || !slices.Equal(old.Paths, r.Paths):
		return RuleChanged
	case old.State == RuleChanged:
		return RuleChanged
	}
	return RuleHeld
}

// drop takes back the rule at i, if there is one. It stays among the rules for
// the next reply, unless no reply was given it.
func (w *ruleWatch) drop(g *given, i int) {
	if i < 0 {
		return
	}
	r := &g.rules[i]
	switch {
	case !w.repliedBefore || r.State == RuleNew:
		g.rules = slices.Delete(g.rules, i, i+1)
	case w.asked != nil && w.asked.Moved != nil && r.Layer != contract.RuleScopeGlobal:
		r.State = RuleLeft
	default:
		r.State = RuleDropped
	}
}

// askedAnew starts what follows a message of the person: what the reply before
// it was given is new no more, and what that reply lost is gone.
func (w *ruleWatch) askedAnew(message *Item) {
	w.asked = message
	if !w.shown {
		return
	}
	w.shown, w.repliedBefore = false, true
	var rules []Rule
	for _, r := range w.given.rules {
		switch {
		case r.State == RuleDropped || r.State == RuleLeft:
			continue
		case r.closed:
			r.State, r.closed = RuleHeld, false
			w.given.out = append(slices.Clone(w.given.out), r)
			continue
		}
		r.State = RuleHeld
		rules = append(rules, r)
	}
	w.given.rules = rules
}

// segmentClosed folds in a Segment, and keeps what it left for a Session that
// goes back to a point after it.
func (s *State) segmentClosed(segment core.Segment) {
	// A Segment that others were merged into closes nothing more, so no notice leaves the Context with it.
	if len(segment.Merged) > 0 {
		return
	}
	s.rules.segmentClosed(segment, s.head)
	s.past.given = append(s.past.given, s.rules.given)
}

// segmentClosed marks the rules for some files whose notice the Segment of the
// Event number took out of the Context: the harness gives each again as a Tool
// call touches such a file, while it gives the rules that always hold again at
// once.
func (w *ruleWatch) segmentClosed(segment core.Segment, number uint64) {
	w.given.number = number
	w.given.rules = slices.Clone(w.given.rules)
	for i, r := range w.given.rules {
		if len(r.Paths) > 0 && r.at <= segment.Source.ToNumber {
			w.given.rules[i].closed = true
		}
	}
}

// wentBack takes back what the model was given after the point the Session
// went back to, where items is the conversation as it stands there.
func (w *ruleWatch) wentBack(past *branches, items []*Item) {
	w.given = given{}
	for _, g := range past.given {
		if past.holds(g.number, now) {
			w.given = g
		}
	}
	w.asked = nil
	w.repliedBefore = false
	w.shown = slices.ContainsFunc(items, func(it *Item) bool {
		return it.Kind == ItemReply || it.Kind == ItemThinking || it.Kind == ItemTool
	})
}

// same reports whether two rules are one: a rule is its file, and one with no
// file its name in its layer.
func (r Rule) same(o Rule) bool {
	if r.Path != "" || o.Path != "" {
		return r.Path == o.Path
	}
	return r.Slug == o.Slug && r.Layer == o.Layer
}

// withKey is the index of the rule a key names as "layer:source:slug", or -1.
// The source is the folder its file is under: of two such files, the nearer
// one is the source's own, and the other of a folder inside it.
func (g *given) withKey(key string) int {
	name, ok := contract.ParseRuleKey(key)
	if !ok {
		return -1
	}
	at := -1
	for i, r := range g.rules {
		if r.Slug != name.Slug || r.Layer != name.Layer || !isUnder(name.Source, r.Path) {
			continue
		}
		if at < 0 || len(r.Path) < len(g.rules[at].Path) {
			at = i
		}
	}
	return at
}

// separators are those of a path on any system, since a Client may read a
// Session of another machine.
const separators = `/\`

// isUnder reports whether the file at path may be one of source's: a source
// that is no folder, as a store of rules names itself, is told by no path.
func isUnder(source, path string) bool {
	if path == "" || !strings.ContainsAny(source, separators) {
		return true
	}
	rest, ok := strings.CutPrefix(path, strings.TrimRight(source, separators))
	return ok && strings.IndexAny(rest, separators) == 0
}

// withPath is the index of the file of instructions at path, or -1.
func (g *given) withPath(path string) int {
	return slices.IndexFunc(g.rules, func(r Rule) bool { return r.Slug == "" && r.Path == path })
}

// layerOf is where a file of instructions holds that does not say so itself:
// one in the Session's folder or over it belongs to the folder.
// [LIMITATION] a file of a named Workspace may be in any folder it binds, so
// one for every Session that comes while the Session works there is taken for
// the Workspace's.
func layerOf(path string, place *Place) string {
	if place == nil || place.Folder == "" {
		return contract.RuleScopeGlobal
	}
	end := strings.LastIndexAny(path, separators)
	if place.Name != "" || end > 0 && isUnder(path[:end], place.Folder+separators[:1]) {
		return contract.RuleScopeWorkspace
	}
	return contract.RuleScopeGlobal
}
