package window

import (
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// ruleOf is a rule as a conversation's items carry it.
func ruleOf(slug string, state timeline.RuleState) timeline.Rule {
	return timeline.Rule{Slug: slug, Path: "/work/alpha/.gotato/rules/" + slug + ".md", Layer: "workspace", Text: "Rule " + slug + ".", State: state}
}

// The rules of an answer stand on the last line of its work that is over, and
// on a line of their own only when they are news and there was no work.
func TestTheRulesOfAnAnswerStandOnOneRow(t *testing.T) {
	held, added := []timeline.Rule{ruleOf("a", "")}, []timeline.Rule{ruleOf("a", ""), ruleOf("b", timeline.RuleNew)}
	for _, c := range []struct {
		name, items string
		rules       []timeline.Rule
		running     bool
		want        string
	}{
		{"work", "user think tool answer", held, false, "user [think tool]* answer"},
		{"a thought alone", "user think answer", held, false, "user [think]* answer"},
		{"two runs of work", "user tool answer tool answer", held, false, "user [tool] answer [tool]* answer"},
		{"held, with no work", "user answer", held, false, "user answer"},
		{"news, with no work", "user answer", added, false, "user []* answer"},
		{"news, while it is written", "user text", added, true, "user []* text"},
		{"work under way", "user tool", added, true, "user [tool live]"},
		{"stopped before anything", "user stop", added, false, "user stop"},
	} {
		items := itemsOf(c.items)
		for _, it := range items {
			if it.OfModel() {
				it.Rules = c.rules
			}
		}
		if got := rowsWithRules(streamRows(items, timeline.Run{Running: c.running}, nil)); got != c.want {
			t.Errorf("%s: rows = %q, want %q", c.name, got, c.want)
		}
	}
}

// rowsWithRules writes rows as rowsAs does, with a star after each that holds
// rules and no bar.
func rowsWithRules(rows []streamRow) string {
	var out []string
	for _, r := range rows {
		star := ""
		if len(r.rules) > 0 {
			star = "*"
		}
		r.parted = false
		out = append(out, rowsAs([]streamRow{r})+star)
	}
	return strings.Join(out, " ")
}

// Each message's answer has the rules it was given, and not those of another.
func TestEachAnswerHasItsOwnRules(t *testing.T) {
	items := slices.Concat(itemsOf("user tool answer"), itemsOf("user tool answer"))
	for i, it := range items {
		it.ID += string(rune('0' + i))
		if it.OfModel() {
			it.Rules = []timeline.Rule{ruleOf([]string{"first", "second"}[i/3], "")}
		}
	}
	rows := streamRows(items, timeline.Run{}, nil)
	if len(rows) != 6 || rows[1].rules[0].Slug != "first" || rows[4].rules[0].Slug != "second" {
		t.Errorf("rows = %+v", rows)
	}
}

func TestTheRulesOfAnAnswerInAFewWords(t *testing.T) {
	for _, c := range []struct {
		states []timeline.RuleState
		want   string
		news   bool
	}{
		{[]timeline.RuleState{""}, "1 rule", false},
		{[]timeline.RuleState{"", ""}, "2 rules", false},
		{[]timeline.RuleState{"", timeline.RuleNew}, "1 new rule", true},
		{[]timeline.RuleState{timeline.RuleNew, timeline.RuleNew}, "2 new rules", true},
		{[]timeline.RuleState{"", timeline.RuleChanged}, "Rules changed", true},
		{[]timeline.RuleState{timeline.RuleNew, timeline.RuleLeft}, "Rules changed", true},
		{[]timeline.RuleState{timeline.RuleDropped}, "Rules changed", true},
	} {
		var rules []timeline.Rule
		for _, state := range c.states {
			rules = append(rules, ruleOf("a", state))
		}
		if got, news := rulesLabel(rules); got != c.want || news != c.news {
			t.Errorf("%q = %q, %v, want %q, %v", c.states, got, news, c.want, c.news)
		}
	}
}

func TestTheNewsOfTheRulesComesFirst(t *testing.T) {
	var got []string
	for _, r := range inOrder([]timeline.Rule{ruleOf("left", timeline.RuleLeft), ruleOf("held", ""), ruleOf("new", timeline.RuleNew), ruleOf("changed", timeline.RuleChanged)}) {
		got = append(got, r.Slug)
	}
	if want := []string{"new", "changed", "held", "left"}; !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}
