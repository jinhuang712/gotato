package window

import (
	"slices"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// withRules puts the rules the model was given for what answers each message
// on the row that says so.
func withRules(rows []streamRow) []streamRow {
	out := make([]streamRow, 0, len(rows))
	for len(rows) > 0 {
		n := len(rows)
		if i := slices.IndexFunc(rows[1:], streamRow.asks); i >= 0 {
			n = i + 1
		}
		out = append(out, answerRules(rows[:n])...)
		rows = rows[n:]
	}
	return out
}

// answerRules are the rows of one message and its answer with their rules, on
// the last line of work that is over. An answer with no such line has one over
// it that holds the rules alone, but only when the rules are news.
func answerRules(rows []streamRow) []streamRow {
	rules := rulesOf(rows)
	if len(rules) == 0 {
		return rows
	}
	for i, r := range slices.Backward(rows) {
		if r.kind == rowWork && !r.live {
			rows[i].rules = rules
			return rows
		}
	}
	if _, news := rulesLabel(rules); !news {
		return rows
	}
	for i, r := range slices.Backward(rows) {
		if r.answers() {
			return slices.Insert(slices.Clone(rows), i, streamRow{kind: rowRules, rules: rules, over: r.item.ID, parted: true})
		}
	}
	return rows
}

// rulesOf are the rules the model was given for the last thing it made among
// rows.
func rulesOf(rows []streamRow) []timeline.Rule {
	for _, r := range slices.Backward(rows) {
		if r.kind == rowItem && r.item.OfModel() {
			return r.item.Rules
		}
		if i := lastFunc(r.work, (*timeline.Item).OfModel); i >= 0 {
			return r.work[i].Rules
		}
	}
	return nil
}

// rulesLabel says what a reply's rules are in a few words, and whether they
// are news: others than those of the reply before.
func rulesLabel(rules []timeline.Rule) (label string, news bool) {
	added := 0
	for _, r := range rules {
		switch r.State {
		case timeline.RuleHeld:
		case timeline.RuleNew:
			added++
		default:
			return "Rules changed", true
		}
	}
	if added > 0 {
		return plural(added, "new rule"), true
	}
	return plural(len(rules), "rule"), false
}

// inOrder are rules as their list shows them: what is news first, then what
// went on holding, then what holds no more.
func inOrder(rules []timeline.Rule) []timeline.Rule {
	rank := func(r timeline.Rule) int {
		switch r.State {
		case timeline.RuleNew, timeline.RuleChanged:
			return 0
		case timeline.RuleHeld:
			return 1
		}
		return 2
	}
	return slices.SortedStableFunc(slices.Values(rules), func(x, y timeline.Rule) int { return rank(x) - rank(y) })
}
