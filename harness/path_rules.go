package harness

import (
	"context"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
)

// pathRulePreparer runs after segmentNoticePreparer in PrepareTurn so file
// accesses made during the latest tool batch automatically append matching
// path-scoped rules at the Context tail without mutating earlier messages.
type pathRulePreparer struct{ h *Harness }

var (
	_ core.TurnPreparer      = pathRulePreparer{}
	_ core.AdvisoryExtension = pathRulePreparer{}
)

func (pathRulePreparer) Advisory() bool { return true }

func (p pathRulePreparer) PrepareTurn(ctx context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	if p.h.cfg.MatchPathRules == nil || pending.Overflow {
		return core.TurnPrepared{}, nil
	}
	holder, ok := pending.Transcript.(recordHolder)
	if !ok || holder == nil {
		return core.TurnPrepared{}, nil
	}
	rec := holder.Record()
	tail := rec.Tail()
	paths := recentAccessedPathsFromEvents(rec.Events(), tail)
	if len(paths) == 0 {
		return core.TurnPrepared{}, nil
	}
	matched, triggered := p.h.matchUnactivatedPathRules(pending.SessionID, paths, activePathRuleKeys(tail))
	if len(matched) == 0 {
		return core.TurnPrepared{}, nil
	}
	if err := flushBeforeNotice(ctx, pending); err != nil {
		return core.TurnPrepared{}, err
	}
	letter := postoffice.RulesActivated(string(pending.SessionID), triggered, matched)
	if err := p.h.office.Send(ctx, letter); err != nil {
		return core.TurnPrepared{}, err
	}
	return core.TurnPrepared{Changed: true}, nil
}

func (h *Harness) matchUnactivatedPathRules(session models.SessionID, paths []string, active map[string]bool) (matched []rules.Rule, triggered []string) {
	seenRule := map[string]bool{}
	seenPath := map[string]bool{}
	for _, target := range paths {
		for _, r := range h.cfg.MatchPathRules(session, target) {
			if active[r.Key] || seenRule[r.Key] {
				continue
			}
			seenRule[r.Key] = true
			matched = append(matched, r)
			if !seenPath[target] {
				seenPath[target] = true
				triggered = append(triggered, target)
			}
		}
	}
	rules.Sort(matched)
	return matched, triggered
}

// recentAccessedPathsFromEvents collects deduplicated file paths touched by
// successful file tools in the latest tool batch of the current Run/Turn,
// staying robust across queued same-Run steer messages while never matching
// historical file accesses from earlier Turns or Runs.
func recentAccessedPathsFromEvents(events []core.Event, tail []models.Message) []string {
	if len(events) == 0 {
		return recentAccessedPaths(tail)
	}
	inTail := tailMessageIndex(tail)
	var rev []string
	for _, ev := range slices.Backward(events) {
		switch e := ev.(type) {
		case core.ToolResultCommitted:
			if p, ok := tailToolResultPath(e.Message, inTail); ok {
				rev = append(rev, p)
			}
		case core.RunStarted, core.ReplyEnded, core.ReplyCutOff, core.SessionRewound:
			return uniqueChronological(rev)
		}
	}
	return uniqueChronological(rev)
}

func tailMessageIndex(tail []models.Message) map[models.MessageID]bool {
	inTail := make(map[models.MessageID]bool, len(tail))
	for _, m := range tail {
		if m.ID != "" {
			inTail[m.ID] = true
		}
	}
	return inTail
}

func tailToolResultPath(m models.Message, inTail map[models.MessageID]bool) (string, bool) {
	if m.ID != "" && !inTail[m.ID] {
		return "", false
	}
	return toolResultFilePath(m)
}

// recentAccessedPaths collects deduplicated file paths touched by successful
// file tools in the most recent tool batch at the end of tail. It stops at the
// preceding assistant or user message so newly added globs never retroactively
// match historical file accesses.
func recentAccessedPaths(tail []models.Message) []string {
	var rev []string
	for _, m := range slices.Backward(tail) {
		switch m.Role {
		case models.RoleNotice:
			continue
		case models.RoleToolResult:
			if p, ok := toolResultFilePath(m); ok {
				rev = append(rev, p)
			}
		default:
			return uniqueChronological(rev)
		}
	}
	return uniqueChronological(rev)
}

func toolResultFilePath(m models.Message) (string, bool) {
	res := m.ToolResult
	if res == nil || res.Status != models.ToolResultStatusOK {
		return "", false
	}
	// [CONTRACT] Scratchpad reads/writes are ephemeral harness internals and never trigger path-scoped rules.
	if res.Metadata[contract.MetaScratchpad] == "true" {
		return "", false
	}
	p := res.Metadata[contract.MetaPath]
	return p, p != ""
}

func uniqueChronological(rev []string) []string {
	if len(rev) == 0 {
		return nil
	}
	slices.Reverse(rev)
	seen := make(map[string]bool, len(rev))
	out := make([]string, 0, len(rev))
	for _, p := range rev {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// activePathRuleKeys reconstructs the set of path-scoped rule keys currently
// active in the uncompacted Context tail by replaying trusted rules_activated
// and rules_changed notices chronologically.
func activePathRuleKeys(tail []models.Message) map[string]bool {
	active := map[string]bool{}
	for _, m := range tail {
		applyPathRuleNotice(active, m)
	}
	return active
}

func applyPathRuleNotice(active map[string]bool, m models.Message) {
	if m.Role != models.RoleNotice || m.Notice == nil {
		return
	}
	switch m.Notice.Kind {
	case postoffice.NoticeRulesActivated:
		for _, k := range postoffice.ActivatedRuleKeys(models.TextOf(m)) {
			active[k] = true
		}
	case postoffice.NoticeRulesChanged:
		for _, k := range postoffice.RemovedRuleKeys(models.TextOf(m)) {
			delete(active, k)
		}
	}
}
