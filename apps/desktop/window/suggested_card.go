package window

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The two ways through the suggestions.
var (
	iconPrevious = icon(`<path d="M12.5 8h-9M7 4.5 3.5 8 7 11.5"/>`)
	iconNext     = icon(`<path d="M3.5 8h9M9 4.5 12.5 8 9 11.5"/>`)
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

// ruleCard builds the card over the composer that asks about the rules the
// Agent suggests, one at a time, while any waits in the open conversation. All
// there is to press is on its last line, which stays where it is as the card
// grows upward with a longer rule.
func (a *App) ruleCard() {
	a.followSuggestion()
	now := ui.NewMemoFunc(a.suggestionNow, nil)
	ui.Show(func() bool { return now.Get().ID != "" }, func() {
		a.block().Key("suggested-rule").Style(s.Padding(gapLoose*2, gapLoose+2, gapLoose+2, gapLoose*2)).Children(func() {
			ui.Row().Style(s.Gap(gapTight+1), s.TextColor(a.look.text2)).Children(func() {
				a.mark(iconRule, a.look.text2, toolIconSize)
				ui.Text(func() string { return suggestedKinds[now.Get().Action] }).Style(s.FontSize(sizeUI), s.SingleLine(true), s.NoShrink(true))
				ui.Text(func() string {
					p := now.Get()
					return "For " + a.reach(p.Scope, p.Paths, p.Workspace)
				}).Style(s.FontSize(sizeUI), s.TextColor(a.look.muted), s.SingleLine(true), s.MinWidth(0))
			})
			ui.DynamicOn(func() string { return now.Get().ID }, func(string) { a.suggestedWords(now.Peek()) })
			ui.Row().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Show(func() bool { return now.Get().of > 1 }, func() { a.suggestionPager(now) })
				ui.Spacer()
				a.textButton("dismiss-rule", "Dismiss", nil, nil).Style(s.NoShrink(true), s.Height(answerHeight), s.Padding(0, dismissPad)).OnClick(a.dismissSuggestion)
				a.textButton("approve-rule", "Approve", nil, nil).Style(s.NoShrink(true), s.Height(answerHeight), s.Padding(0, approvePad), solidLook, sendAction, s.Hover(s.Background(a.look.solid))).OnClick(a.approveSuggestion)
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

// suggestedWords builds what a suggestion says: the rule as its file will hold
// it, under what it was, the Agent's reason, and what the last answer could
// not do.
func (a *App) suggestedWords(p suggestion) {
	was, say := p.Was, strings.TrimSpace(p.Body)
	switch {
	case p.Action == contract.ProposalActionDisable:
		was, say = say, ""
	case strings.TrimSpace(was) == say:
		was = ""
	}
	ui.Column().Style(s.Gap(gapTight), s.Padding(gapLoose+2, gapLoose, gapLoose*2-2, 0)).Children(func() {
		scrolling(suggestedMax, func() {
			ui.Column().Style(s.Gap(gapTight)).Children(func() {
				rule := s.Of(s.FontSize(sizeBody), s.LineHeight(1.5))
				if was != "" {
					ui.Text(strings.TrimSpace(was)).Style(rule, s.TextColor(a.look.muted), s.Strikethrough(true))
				}
				if say != "" {
					ui.Text(say).Selectable().Style(rule, s.TextColor(a.look.text), s.FontWeight(s.Weight(weightMedium)))
				}
			})
		})
		if p.Reason != "" {
			ui.Text(p.Reason).Style(s.FontSize(sizeUI), s.LineHeight(1.45), s.TextColor(a.look.text2), s.MaxLines(ruleLines))
		}
		ui.Show(func() bool { return a.suggested.problem.Get() != "" }, func() {
			ui.Text(a.suggested.problem).Selectable().Style(s.FontSize(sizeUI), s.LineHeight(1.45), s.TextColor(a.look.bad))
		})
	})
}

// suggestionPager builds the way to the other suggestions, and which one this
// is.
func (a *App) suggestionPager(now *ui.Memo[suggestion]) {
	arrow := func(key string, svg *ui.SVG, label string, by int, off func() bool) ui.Element {
		return a.iconButton(key, svg, label).Disabled(off).Style(s.Disabled(s.Opacity(alphaMuted))).OnClick(func() { a.turnSuggestion(by) })
	}
	arrow("previous-rule", iconPrevious, "Previous", -1, func() bool { return now.Get().at == 0 }).Style(s.Margin(0, 0, 0, -gapTight))
	ui.Text(func() string { return fmt.Sprintf("%d of %d", now.Get().at+1, now.Get().of) }).
		Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.FontFeatures("tnum"), s.SingleLine(true), s.Padding(0, 2))
	arrow("next-rule", iconNext, "Next", 1, func() bool { return now.Get().at+1 >= now.Get().of })
}
