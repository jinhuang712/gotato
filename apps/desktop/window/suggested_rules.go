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
	// a is the App the suggestions are shown in.
	a *App
	// list is oldest first.
	list *mirror[[]contract.RuleProposal]
	// at is the one the card shows.
	at *ui.Signal[suggestionPlace]
	// shownAt is when the card came to show another.
	shownAt time.Time
	// refused is the last answer that the Daemon did not take.
	refused *ui.Signal[refusedAnswer]
}

// refusedAnswer is why an answer to a suggestion was refused, which is said with
// the suggestion of that ID and with no other.
type refusedAnswer struct{ id, why string }

// suggestionAnswer is the key of an answer on its way: one goes at a time.
const suggestionAnswer = "answer"

// suggestionPlace is a suggestion by its ID, and where it last stood among
// those of its conversation, for when it is gone.
type suggestionPlace struct {
	session, id string
	at          int
}

func newSuggestedRules(a *App) *suggestedRules {
	r := &suggestedRules{a: a, at: ui.NewSignal(suggestionPlace{}), refused: ui.NewSignal(refusedAnswer{})}
	// [LIMITATION] suggestions that could not be read stay as they were, and are asked for again with the next notice: nobody waits for them.
	r.list = newMirror(a.daemon, waitingRules, func(error) { r.keepPlace() })
	return r
}

// waitingRules reads the suggestions that wait, oldest first, and none while
// the person has the feature turned off.
func waitingRules() daemonCall[[]contract.RuleProposal] {
	return func(daemon Backend, ctx context.Context) ([]contract.RuleProposal, error) {
		features, err := daemon.Experimental(ctx)
		if err != nil || !features.Flags.Remember {
			return nil, err
		}
		waiting, err := daemon.RuleProposals(ctx, contract.ProposalStatusPending)
		slices.SortStableFunc(waiting.Proposals, func(x, y contract.RuleProposal) int { return x.CreatedAt.Compare(y.CreatedAt) })
		return waiting.Proposals, err
	}
}

// keepPlace has the card keep the suggestion it shows, wherever that stands now
// in the list.
func (r *suggestedRules) keepPlace() {
	place := r.at.Peek()
	if i := slices.IndexFunc(suggestedIn(r.list.Peek(), place.session), func(p contract.RuleProposal) bool { return p.ID == place.id }); i >= 0 {
		place.at = i
		r.at.Set(place)
	}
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
func (r *suggestedRules) suggestionNow() suggestion {
	session := r.a.convs.selected.Get()
	list, place := suggestedIn(r.list.Get(), session), r.at.Get()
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
func (r *suggestedRules) turnSuggestion(by int) {
	now := ui.Untrack(r.suggestionNow)
	list := suggestedIn(r.list.Peek(), now.SessionID)
	if to := now.at + by; to >= 0 && to < len(list) {
		r.at.Set(suggestionPlace{session: now.SessionID, id: list[to].ID, at: to})
	}
}

// followSuggestion notes when the card comes to show another suggestion.
func (r *suggestedRules) followSuggestion() {
	ui.Watch(func() string { return r.suggestionNow().ID }, func(_, _ string) { r.shownAt = r.a.now() })
}

// problemWith is why the last answer to a suggestion was refused, and "" when it
// was not. A binding that calls it follows the refusals.
func (r *suggestedRules) problemWith(id string) string {
	if refused := r.refused.Get(); refused.id == id {
		return refused.why
	}
	return ""
}

// approveSuggestion writes the suggestion shown to its rule's file, which the
// tasks under way go on without.
func (r *suggestedRules) approveSuggestion() {
	a := r.a
	r.answerSuggestion("The rule could not be saved", func(daemon Backend, ctx context.Context, id string) error {
		_, err := daemon.ApproveRuleProposal(ctx, id, contract.ApproveProposal{})
		return err
	}, func(p suggestion) {
		a.convs.settingsChanged(func(cv *conversation) bool {
			return p.Scope == contract.RuleScopeGlobal || a.spaces.givenRulesOf(cv, p.Workspace)
		})
	})
}

// dismissSuggestion puts the suggestion shown away.
func (r *suggestedRules) dismissSuggestion() {
	r.answerSuggestion("The suggestion could not be dismissed", func(daemon Backend, ctx context.Context, id string) error {
		_, err := daemon.DismissRuleProposal(ctx, id)
		return err
	}, func(suggestion) {})
}

// answerSuggestion gives the Daemon an answer to the suggestion shown, whose
// place the next one takes while the card still shows it, or says with it what
// failed. taken follows an answer the Daemon took.
func (r *suggestedRules) answerSuggestion(failed string, answer func(daemon Backend, ctx context.Context, id string) error, taken func(suggestion)) {
	a := r.a
	now := ui.Untrack(r.suggestionNow)
	// [IMPORTANT] the next suggestion comes under the pointer, so the second click of a double click would answer one nobody has read.
	if now.ID == "" || r.list.waits(suggestionAnswer) || a.now().Sub(r.shownAt) < suggestionRest {
		return
	}
	r.refused.Set(refusedAnswer{})
	a.draft.focus()
	r.list.change(change[[]contract.RuleProposal]{key: suggestionAnswer, send: func(daemon Backend, ctx context.Context) error {
		return answer(daemon, ctx, now.ID)
	}}, func(err error) {
		if err != nil {
			r.refused.Set(refusedAnswer{now.ID, problemOf(failed, err)})
			return
		}
		if ui.Untrack(r.suggestionNow).ID == now.ID {
			r.at.Set(suggestionPlace{session: now.SessionID, at: now.at})
		}
		r.list.learn(func(list []contract.RuleProposal) []contract.RuleProposal {
			return slices.DeleteFunc(slices.Clone(list), func(p contract.RuleProposal) bool { return p.ID == now.ID })
		})
		taken(now)
	})
}
