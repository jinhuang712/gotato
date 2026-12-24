package window

import (
	"cmp"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The two ways through the suggestions.
var (
	iconArrowLeft  = icon(`<path d="M12.5 8h-9M7 4.5 3.5 8 7 11.5"/>`)
	iconArrowRight = icon(`<path d="M3.5 8h9M9 4.5 12.5 8 9 11.5"/>`)
)

// The sizes of the card of a suggested rule, in points: the height of its two
// answers and the room beside their words, and the most room its rule takes
// before it scrolls.
const (
	answerHeight = 32
	dismissPad   = 14
	approvePad   = 18
	suggestedMax = 240
)

// The heights of a line of the card, in sizes of its letters: of the rule, and
// of the smaller text under it.
const (
	suggestedLeading = 1.5
	underRuleLeading = 1.45
)

// underRule are the letters of the smaller text around the rule.
var underRule = s.Of(s.FontSize(sizeUI), s.LineHeight(underRuleLeading))

// ruleCard builds the card over the composer that asks about the rules the
// Agent suggests, one at a time, while any waits in the open conversation. All
// there is to press is on its last line, which stays where it is as the card
// grows upward with a longer rule.
func (r *suggestedRules) ruleCard() {
	a := r.a
	r.followSuggestion()
	now := ui.NewMemoFunc(r.suggestionNow, nil)
	ui.Show(func() bool { return now.Get().ID != "" }, func() {
		block().Key("suggested-rule").Style(s.Padding(gapLoose*2, gapLoose+2, gapLoose+2, gapLoose*2)).Children(func() {
			ui.Row().Style(s.Gap(gapTight+1), s.TextColor(colors.text2)).Children(func() {
				iconIn(iconRule, colors.text2, toolIconSize)
				ui.Text(func() string { return suggestedKinds[now.Get().Action] }).Style(s.FontSize(sizeUI), s.SingleLine(true), s.NoShrink(true))
				ui.Text(func() string {
					p := now.Get()
					return "For " + a.spaces.reach(p.Scope, p.Paths, p.Workspace)
				}).Style(s.FontSize(sizeUI), s.TextColor(colors.muted), s.SingleLine(true), s.MinWidth(0))
			})
			ui.DynamicOn(func() string { return now.Get().ID }, func(string) { r.suggestedWords(now.Peek()) })
			ui.Row().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Show(func() bool { return now.Get().of > 1 }, func() { r.suggestionPager(now) })
				ui.Spacer()
				textButton("dismiss-rule", "Dismiss", nil, nil).Style(s.NoShrink(true), s.Height(answerHeight), s.Padding(0, dismissPad)).OnClick(r.dismissSuggestion)
				textButton("approve-rule", "Approve", nil, nil).
					Style(s.NoShrink(true), s.Height(answerHeight), s.Padding(0, approvePad), solidLook, sendAction, s.Hover(s.Background(colors.solid))).OnClick(r.approveSuggestion)
			})
		})
	})
}

// suggestedKinds name a suggestion by what it does to a rule.
var suggestedKinds = map[string]string{
	contract.ProposalActionCreate:  "New rule",
	contract.ProposalActionUpdate:  "Change a rule",
	contract.ProposalActionDisable: "Turn off a rule",
}

// suggestedWords builds what a suggestion says: the rule, what it sets beside the
// rule's text, the Agent's reason, and why
// the last answer to it was refused.
func (r *suggestedRules) suggestedWords(p suggestion) {
	ui.Column().Style(s.Gap(gapTight), s.Padding(gapLoose+2, gapLoose, gapLoose*2-2, 0)).Children(func() {
		scrolling(suggestedMax, func() { r.suggestedText(p) })
		if weight := p.weight(); weight != "" && !p.sameText() {
			ui.Text(weight).Style(underRule, s.TextColor(colors.muted))
		}
		if p.Reason != "" {
			ui.Text(p.Reason).Style(underRule, s.TextColor(colors.text2), s.MaxLines(ruleLines))
		}
		problem := func() string { return r.problemWith(p.ID) }
		ui.Show(func() bool { return problem() != "" }, func() {
			ui.Text(problem).Selectable().Style(underRule, s.TextColor(colors.bad))
		})
	})
}

// suggestedText builds the rule as its file will hold it, under what it was. A
// text that stays is no news: it is quieter than one that is, and stands under
// what changes around it, which a long rule would push out of sight.
func (r *suggestedRules) suggestedText(p suggestion) {
	was, say := strings.TrimSpace(p.Was), strings.TrimSpace(p.Body)
	look := s.Of(s.TextColor(colors.text), s.FontWeight(weightMedium))
	switch {
	case p.Action == contract.ProposalActionDisable:
		was, say = say, ""
	case p.sameText():
		was, look = "", s.Of(s.TextColor(colors.text2))
	}
	rule := s.Of(s.FontSize(sizeBody), s.LineHeight(suggestedLeading))
	ui.Column().Style(s.Gap(gapTight)).Children(func() {
		if p.sameText() {
			ui.Text(func() string { return r.aroundText(p) }).Selectable().Style(underRule, s.TextColor(colors.text))
		}
		if was != "" {
			ui.Text(was).Style(rule, s.TextColor(colors.muted), s.Strikethrough(true))
		}
		if say != "" {
			ui.Text(say).Selectable().Style(rule, look)
		}
	})
}

// sameText reports whether a suggestion changes a rule and leaves its text as it
// is.
func (p suggestion) sameText() bool {
	return p.Action == contract.ProposalActionUpdate && strings.TrimSpace(p.Was) == strings.TrimSpace(p.Body)
}

// rulePriorities are the priorities of a rule that are not the normal one, in
// words.
var rulePriorities = map[string]string{contract.RulePriorityHigh: "high priority", contract.RulePriorityLow: "low priority"}

// weight says how much a suggested rule counts, and nothing when that is as much
// as most do or the rule is turned off.
func (p suggestion) weight() string {
	priority := rulePriorities[p.Priority]
	switch {
	case p.Action == contract.ProposalActionDisable:
		return ""
	case p.Required:
		return capitalized(priority)
	case priority == "":
		return "A preference, not a must"
	}
	return "A preference with " + priority
}

// aroundText says all that a suggestion with the text of its rule sets beside it,
// also what most rules have: the change is in there, and a suggestion does not
// tell what the rule had before. A binding that calls it follows the names of the
// Workspaces.
func (r *suggestedRules) aroundText(p suggestion) string {
	kind := "a preference"
	if p.Required {
		kind = "a must"
	}
	says := "The text stays the same. The rule will be " + kind + " with " + cmp.Or(rulePriorities[p.Priority], "normal priority") +
		", for " + r.a.spaces.reach(p.Scope, p.Paths, p.Workspace) + "."
	if p.Enabled != nil && !*p.Enabled {
		says += " It stays off."
	}
	if p.Description != "" {
		says += " Its description will be “" + strings.TrimSuffix(p.Description, ".") + "”."
	}
	return says
}

// suggestionPager builds the way to the other suggestions, and which one this
// is.
func (r *suggestedRules) suggestionPager(now *ui.Memo[suggestion]) {
	arrow := func(key string, svg *ui.SVG, label string, by int, off func() bool) ui.Element {
		return iconButton(key, svg, label).Disabled(off).Style(s.Disabled(s.Opacity(alphaMuted))).OnClick(func() { r.turnSuggestion(by) })
	}
	arrow("previous-rule", iconArrowLeft, "Previous", -1, func() bool { return now.Get().at == 0 }).Style(s.Margin(0, 0, 0, -gapTight))
	ui.Text(func() string { return outOf{now.Get().at + 1, now.Get().of}.words() }).
		Style(s.FontSize(sizeUI), s.TextColor(colors.text2), s.FontFeatures("tnum"), s.SingleLine(true), s.Padding(0, 2))
	arrow("next-rule", iconArrowRight, "Next", 1, func() bool { return now.Get().at+1 >= now.Get().of })
}
