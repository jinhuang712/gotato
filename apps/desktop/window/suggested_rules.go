package window

import (
	"context"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// suggestionRest is how long a suggestion shows before the window takes an
// answer to it.
const suggestionRest = 500 * time.Millisecond

// suggestedRules is the changes of rules that Agents suggest and that wait for
// the person's answer, as the Daemon last listed them.
type suggestedRules struct {
	// list is oldest first, and asks counts the questions for it, so that an
	// answer an older one brings late changes nothing.
	list *ui.Signal[[]contract.RuleProposal]
	asks int
	// at is the one the card shows.
	at *ui.Signal[suggestionPlace]
	// shownAt is when the card came to show another, and answering says the
	// Daemon was given an answer and has not taken it yet.
	shownAt   time.Time
	answering bool
	// problem is what the last answer could not do.
	problem *ui.Signal[string]
}

// suggestionPlace is a suggestion by its ID, and where it last stood among
// those of its conversation, for when it is gone.
type suggestionPlace struct {
	session, id string
	at          int
}

func newSuggestedRules() suggestedRules {
	return suggestedRules{list: ui.NewSignalFunc([]contract.RuleProposal(nil), nil), at: ui.NewSignal(suggestionPlace{}), problem: ui.NewSignal("")}
}

// reloadSuggested asks the Daemon for the suggestions that wait.
func (a *App) reloadSuggested() {
	a.suggested.asks++
	ask := a.suggested.asks
	go func() {
		list, err := a.waitingRules()
		a.cfg.Post(func() {
			// [LIMITATION] suggestions that could not be read stay as they were, and are asked for again with the next notice: nobody waits for them.
			if err == nil && ask == a.suggested.asks {
				a.setSuggested(list)
			}
		})
	}()
}

// waitingRules reads the suggestions that wait, oldest first, and none while
// the person has the feature turned off.
func (a *App) waitingRules() ([]contract.RuleProposal, error) {
	features, err := a.cfg.Backend.Experimental(a.ctx)
	if err != nil || !features.Flags.Remember {
		return nil, err
	}
	waiting, err := a.cfg.Backend.RuleProposals(a.ctx, contract.ProposalStatusPending)
	slices.SortStableFunc(waiting.Proposals, func(x, y contract.RuleProposal) int { return x.CreatedAt.Compare(y.CreatedAt) })
	return waiting.Proposals, err
}

// setSuggested takes the suggestions that wait. The card keeps the one it
// shows, wherever that stands now.
func (a *App) setSuggested(list []contract.RuleProposal) {
	place := a.suggested.at.Peek()
	if i := slices.IndexFunc(suggestedIn(list, place.session), func(p contract.RuleProposal) bool { return p.ID == place.id }); i >= 0 {
		place.at = i
		a.suggested.at.Set(place)
	}
	a.suggested.list.Set(list)
}

// suggestedIn are the suggestions of list that came from a conversation.
func suggestedIn(list []contract.RuleProposal, session string) []contract.RuleProposal {
	var in []contract.RuleProposal
	for _, p := range list {
		if session != "" && p.SessionID == session {
			in = append(in, p)
		}
	}
	return in
}

// suggestion is what the card over the composer shows: one change of a rule,
// and where it stands among those of the open conversation.
type suggestion struct {
	contract.RuleProposal
	at, of int
}

// suggestionNow is the suggestion the card shows: the one the person turned
// to, or the one that came to its place once it was answered. It has no ID
// while none waits. A binding that calls it follows the suggestions.
func (a *App) suggestionNow() suggestion {
	session := a.selected.Get()
	list, place := suggestedIn(a.suggested.list.Get(), session), a.suggested.at.Get()
	if len(list) == 0 {
		return suggestion{}
	}
	at := slices.IndexFunc(list, func(p contract.RuleProposal) bool { return p.ID == place.id })
	if at < 0 && place.session == session {
		at = min(place.at, len(list)-1)
	}
	at = max(at, 0)
	return suggestion{RuleProposal: list[at], at: at, of: len(list)}
}

// turnSuggestion shows the suggestion by places after the one shown.
func (a *App) turnSuggestion(by int) {
	now := ui.Untrack(a.suggestionNow)
	list := suggestedIn(a.suggested.list.Peek(), now.SessionID)
	if to := now.at + by; to >= 0 && to < len(list) {
		a.suggested.at.Set(suggestionPlace{session: now.SessionID, id: list[to].ID, at: to})
	}
}

// followSuggestion notes when the card comes to show another suggestion, which
// ends what is said of the one before it.
func (a *App) followSuggestion() {
	ui.Watch(func() string { return a.suggestionNow().ID }, func(_, _ string) {
		a.suggested.shownAt = a.cfg.Now()
		a.suggested.problem.Set("")
	})
}

// approveSuggestion writes the suggestion shown to its rule's file, which the
// tasks under way go on without.
func (a *App) approveSuggestion() {
	a.answerSuggestion("The rule could not be saved", func(ctx context.Context, id string) error {
		_, err := a.cfg.Backend.ApproveRuleProposal(ctx, id, contract.ApproveProposal{})
		return err
	}, func(p suggestion) {
		a.settingsChanged(func(cv *conversation) bool {
			return p.Scope == contract.RuleScopeGlobal || a.givenRulesOf(cv, p.Workspace)
		})
	})
}

// givenRulesOf reports whether a conversation is given the rules of folder: it
// works in that very folder, or in a named Workspace that has it.
func (a *App) givenRulesOf(cv *conversation, folder string) bool {
	info, _ := a.session(cv.id)
	if info.Workspace == "" || folder == "" {
		return false
	}
	space, _ := a.spaceByDir(info.Workspace)
	return info.Workspace == folder || slices.ContainsFunc(space.Folders, func(f contract.WorkspaceFolder) bool { return a.expand(f.Path) == folder })
}

// dismissSuggestion puts the suggestion shown away.
func (a *App) dismissSuggestion() {
	a.answerSuggestion("The suggestion could not be dismissed", func(ctx context.Context, id string) error {
		_, err := a.cfg.Backend.DismissRuleProposal(ctx, id)
		return err
	}, func(suggestion) {})
}

// answerSuggestion gives the Daemon an answer to the suggestion shown, whose
// place the next one takes, or says what failed. taken follows an answer the
// Daemon took.
func (a *App) answerSuggestion(failed string, answer func(ctx context.Context, id string) error, taken func(suggestion)) {
	now := ui.Untrack(a.suggestionNow)
	// [IMPORTANT] the next suggestion comes under the pointer, so the second click of a double click would answer one nobody has read.
	if now.ID == "" || a.suggested.answering || a.cfg.Now().Sub(a.suggested.shownAt) < suggestionRest {
		return
	}
	a.suggested.answering = true
	a.suggested.problem.Set("")
	a.focusComposer()
	go func() {
		err := answer(a.ctx, now.ID)
		a.cfg.Post(func() {
			a.suggested.answering = false
			if err != nil {
				a.suggested.problem.Set(problemOf(failed, err))
			} else {
				a.suggested.at.Set(suggestionPlace{session: now.SessionID, at: now.at})
				a.suggested.list.Set(slices.DeleteFunc(slices.Clone(a.suggested.list.Peek()), func(p contract.RuleProposal) bool { return p.ID == now.ID }))
				taken(now)
			}
			a.reloadSuggested()
		})
	}()
}
