package timeline

import (
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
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

	// key is what the harness tells it from every other by.
	key string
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
func (s *State) ruleNotice(kind string, message models.Message) bool {
	switch kind {
	case contract.LetterWorkspaceContext, contract.LetterRulesActivated, contract.LetterRulesChanged:
	default:
		return false
	}
	s.rules.notice(kind, message, s.head)
	s.past.given = append(s.past.given, s.rules.given)
	return true
}

// notice folds in the facts of a notice of the kind, that of the Event number.
func (w *ruleWatch) notice(kind string, message models.Message, number uint64) {
	next := given{number: number, rules: slices.Clone(w.given.rules), out: slices.Clone(w.given.out), place: w.given.place}
	var rules []Rule
	// A workspace context gives all the rules that always hold, unless it is an update.
	whole := kind == contract.LetterWorkspaceContext
	for fact, text := range wording.Facts(message) {
		switch {
		case fact.Update:
			whole = false
		case fact.Place != nil:
			w.moveTo(&next, Place(*fact.Place))
		case fact.Rule == nil:
		case fact.Rule.Gone:
			w.drop(&next, slices.IndexFunc(next.rules, func(r Rule) bool { return r.key == fact.Rule.Key }))
		default:
			rules = append(rules, ruleOf(*fact.Rule, text))
		}
	}
	if whole {
		w.dropOthers(&next, rules)
	}
	w.give(&next, rules)
	w.given = next
}

func ruleOf(fact wording.Rule, text string) Rule {
	return Rule{key: fact.Key, Slug: fact.Slug, Layer: fact.Layer, Path: fact.Path, Paths: fact.Paths, Text: strings.TrimSpace(text)}
}

// moveTo notes that the Session works at place, on the person's last message
// when it is another than before.
func (w *ruleWatch) moveTo(g *given, place Place) {
	if g.place != nil && g.place.Folder != place.Folder && w.asked != nil {
		w.asked.Moved = &place
	}
	g.place = &place
}

// dropOthers drops the rules that always held and are none of rules, which are
// all that do now.
func (w *ruleWatch) dropOthers(g *given, rules []Rule) {
	for i, old := range slices.Backward(g.rules) {
		if len(old.Paths) == 0 && !slices.ContainsFunc(rules, old.same) {
			w.drop(g, i)
		}
	}
}

// give adds rules, or puts them in the place of what they were before.
func (w *ruleWatch) give(g *given, rules []Rule) {
	for _, r := range rules {
		r.at = g.number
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
		if past.rewinds.holds(g.number, now) {
			w.given = g
		}
	}
	w.asked = nil
	w.repliedBefore = false
	w.shown = slices.ContainsFunc(items, (*Item).OfModel)
}

// same reports whether two rules are one: a rule is its file, and one with no
// file its name in its layer.
func (r Rule) same(o Rule) bool {
	if r.Path != "" || o.Path != "" {
		return r.Path == o.Path
	}
	return r.Slug == o.Slug && r.Layer == o.Layer
}
