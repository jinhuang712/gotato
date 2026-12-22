package timeline

import (
	"html"
	"path/filepath"
	"regexp"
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

// byModel notes that the model made item, and what it was given for it.
func (s *State) byModel(item *Item) {
	item.Rules = s.given.rules
	s.shown = true
}

// ruleNotice folds in a notice that gives the model its rules or says where
// it works. It reports whether kind is of one.
func (s *State) ruleNotice(kind, text string) bool {
	next := given{number: s.head, rules: slices.Clone(s.given.rules), out: slices.Clone(s.given.out), place: s.given.place}
	switch kind {
	case contract.NoticeWorkspaceContext:
		s.moveTo(&next, text)
		if !strings.HasPrefix(text, "<workspace_delta>") {
			s.giveAll(&next, rulesIn(text))
		}
	case contract.NoticeRulesActivated:
		s.give(&next, rulesIn(text))
	case contract.NoticeRulesChanged:
		for _, key := range contract.RemovedRuleKeys(text) {
			s.drop(&next, next.withKey(key))
		}
		for _, path := range filesRemoved(text) {
			s.drop(&next, next.withPath(path))
		}
		s.give(&next, rulesIn(text))
	default:
		return false
	}
	s.given = next
	s.past.given = append(s.past.given, next)
	return true
}

// moveTo notes the place text names, on the person's last message when it is
// another than before.
func (s *State) moveTo(g *given, text string) {
	place := placeIn(text)
	if place == nil {
		return
	}
	if g.place != nil && g.place.Folder != place.Folder && s.asked != nil {
		s.asked.Moved = place
	}
	g.place = place
}

// giveAll gives rules, which are all that always hold now: another that did is
// dropped.
func (s *State) giveAll(g *given, rules []Rule) {
	for i, old := range slices.Backward(g.rules) {
		if len(old.Paths) == 0 && !slices.ContainsFunc(rules, old.same) {
			s.drop(g, i)
		}
	}
	s.give(g, rules)
}

// give adds rules, or puts them in the place of what they were before.
func (s *State) give(g *given, rules []Rule) {
	for _, r := range rules {
		r.at = s.head
		if r.Layer == "" {
			r.Layer = layerOf(r.Path, g.place)
		}
		if i := slices.IndexFunc(g.rules, r.same); i >= 0 {
			r.State = s.since(g.rules[i], r)
			g.rules[i] = r
			continue
		}
		switch i := slices.IndexFunc(g.out, r.same); {
		case i >= 0:
			r.State = s.since(g.out[i], r)
			g.out = slices.Delete(g.out, i, i+1)
		case s.repliedBefore:
			r.State = RuleNew
		}
		g.rules = append(g.rules, r)
	}
}

// since says what became of old, which reads as r now.
func (s *State) since(old, r Rule) RuleState {
	switch {
	case !s.repliedBefore:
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
func (s *State) drop(g *given, i int) {
	if i < 0 {
		return
	}
	r := &g.rules[i]
	switch {
	case !s.repliedBefore || r.State == RuleNew:
		g.rules = slices.Delete(g.rules, i, i+1)
	case s.asked != nil && s.asked.Moved != nil && r.Layer != contract.RuleScopeGlobal:
		r.State = RuleLeft
	default:
		r.State = RuleDropped
	}
}

// askedAnew starts what follows a message of the person: what the reply before
// it was given is new no more, and what that reply lost is gone.
func (s *State) askedAnew(message *Item) {
	s.asked = message
	if !s.shown {
		return
	}
	s.shown, s.repliedBefore = false, true
	var rules []Rule
	for _, r := range s.given.rules {
		switch {
		case r.State == RuleDropped || r.State == RuleLeft:
			continue
		case r.closed:
			r.State, r.closed = RuleHeld, false
			s.given.out = append(slices.Clone(s.given.out), r)
			continue
		}
		r.State = RuleHeld
		rules = append(rules, r)
	}
	s.given.rules = rules
}

// segmentClosed marks the rules for some files whose notice the Segment took
// out of the Context: the harness gives each again as a Tool call touches such
// a file, while it gives the rules that always hold again at once.
func (s *State) segmentClosed(segment core.Segment) {
	s.closed = segment
	if len(segment.Merged) > 0 {
		return
	}
	s.given.rules = slices.Clone(s.given.rules)
	for i, r := range s.given.rules {
		if len(r.Paths) > 0 && r.at <= segment.Source.ToNumber {
			s.given.rules[i].closed = true
		}
	}
}

// wentBack takes back what the model was given after the point the Session
// went back to.
func (s *State) wentBack() {
	s.given = given{}
	for _, g := range s.past.given {
		if s.past.holds(g.number, now) {
			s.given = g
		}
	}
	s.asked = nil
	s.repliedBefore = false
	s.shown = slices.ContainsFunc(s.items, func(it *Item) bool {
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
// The source is the folder its file is under.
func (g *given) withKey(key string) int {
	layer, rest, _ := strings.Cut(key, ":")
	source, slug, ok := strings.CutLast(rest, ":")
	if !ok {
		return -1
	}
	named := func(r Rule) bool { return r.Slug == slug && r.Layer == layer }
	if i := slices.IndexFunc(g.rules, func(r Rule) bool { return named(r) && strings.HasPrefix(r.Path, source) }); i >= 0 {
		return i
	}
	return slices.IndexFunc(g.rules, named)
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
	dir := filepath.Dir(path)
	if place != nil && place.Folder != "" &&
		(place.Name != "" || place.Folder == dir || strings.HasPrefix(place.Folder, dir+string(filepath.Separator))) {
		return contract.RuleScopeWorkspace
	}
	return contract.RuleScopeGlobal
}

var (
	// blockOpen is the line a rule or a file of instructions starts with. A
	// text of one line ends on it too.
	blockOpen = regexp.MustCompile(`^<(instructions|rule)((?: [a-z]+="[^"]*")+)>(.*)$`)
	blockAttr = regexp.MustCompile(` ([a-z]+)="([^"]*)"`)
	// fileRemoved is the line of a file of instructions that was removed, alone
	// in its notice or in a list.
	fileRemoved = regexp.MustCompile(`^(?:The rules in (.+) were removed during this conversation\..*|- The rules in (.+) were removed and no longer apply\.)$`)
)

// rulesIn returns the rules a notice gives, in its order.
func rulesIn(text string) []Rule {
	var rules []Rule
	eachBlock(text, func(r Rule) { rules = append(rules, r) }, func(string) {})
	return rules
}

// filesRemoved returns the files of instructions a notice says were removed.
func filesRemoved(text string) []string {
	var paths []string
	eachBlock(text, func(Rule) {}, func(line string) {
		if m := fileRemoved.FindStringSubmatch(line); m != nil {
			paths = append(paths, m[1]+m[2])
		}
	})
	return paths
}

// eachBlock calls rule for every rule and file of instructions in text, and
// other for every line outside them.
func eachBlock(text string, rule func(Rule), other func(line string)) {
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		m := blockOpen.FindStringSubmatch(lines[i])
		if m == nil {
			other(lines[i])
			continue
		}
		end := "</" + m[1] + ">"
		body, whole := strings.CutSuffix(m[3], end)
		if !whole {
			n := slices.Index(lines[i+1:], end)
			if m[3] != "" || n < 0 {
				other(lines[i])
				continue
			}
			body = strings.Join(lines[i+1:i+1+n], "\n")
			i += n + 1
		}
		rule(ruleOf(m[2], body))
	}
}

// ruleOf is the Rule of a block's attributes and its text.
func ruleOf(attrs, body string) Rule {
	r := Rule{Text: strings.TrimSpace(body)}
	for _, m := range blockAttr.FindAllStringSubmatch(attrs, -1) {
		switch value := html.UnescapeString(m[2]); m[1] {
		case "id":
			r.Slug = value
		case "layer":
			r.Layer = value
		case "path":
			r.Path = value
		case "paths":
			r.Paths = strings.Split(value, ",")
		}
	}
	return r
}

// placeIn is the place a notice of the workspace context names, or nil when it
// names none.
func placeIn(text string) *Place {
	text = strings.TrimPrefix(text, "<workspace_delta>\n")
	text, ok := strings.CutPrefix(text, "<workspace>\n")
	if !ok {
		return nil
	}
	text, _, _ = strings.Cut(text, "\n</workspace>")
	first, rest, _ := strings.Cut(html.UnescapeString(text), "\n")
	name, named := strings.CutPrefix(first, "Workspace: ")
	switch {
	case named:
		_, dir, _ := strings.Cut(rest, "Commands start in ")
		dir, _, _ = strings.Cut(dir, ", so name files")
		return &Place{Folder: dir, Name: name}
	case strings.HasPrefix(first, "Unbound conversation"):
		return &Place{}
	}
	return &Place{Folder: first}
}
