package harness

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
)

// pathRulePreparer runs after segmentLetterPreparer in PrepareTurn so file
// accesses made during the latest tool batch automatically append matching
// path-scoped rules at the Context tail without mutating earlier messages.
type pathRulePreparer struct{ h *Harness }

var (
	_ core.TurnPreparer      = pathRulePreparer{}
	_ core.AdvisoryExtension = pathRulePreparer{}
)

func (pathRulePreparer) Advisory() bool { return true }

func (p pathRulePreparer) PrepareTurn(ctx context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	held := p.h.cfg.Registry.Held(pending.SessionID)
	if held == nil || pending.Overflow {
		return core.TurnPrepared{}, nil
	}
	rec := recordOf(pending)
	if rec == nil {
		return core.TurnPrepared{}, nil
	}
	tail := rec.Tail()
	paths := recentAccessedPathsFromEvents(rec.Events(), tail)
	if len(paths) == 0 {
		return core.TurnPrepared{}, nil
	}
	matched, triggered := newPathRules(held, paths, activePathRuleKeys(tail))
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

// newPathRules are the rules for some files of snap that hold for one of paths
// and are not active yet, with the paths each was found by.
func newPathRules(snap *registry.Snapshot, paths []string, active map[string]bool) (matched []rules.Rule, triggered []string) {
	seenRule := map[string]bool{}
	seenPath := map[string]bool{}
	for _, target := range paths {
		for _, r := range snap.MatchPathRules(target) {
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
// file tools and commands in the latest tool batch of the current Run/Turn,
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
			if e.Message.ID == "" || inTail[e.Message.ID] {
				rev = appendBackward(rev, toolResultPaths(e.Message))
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

// recentAccessedPaths collects deduplicated file paths touched by file tools
// and commands in the most recent tool batch at the end of tail. It stops at the
// preceding assistant or user message so newly added globs never retroactively
// match historical file accesses.
func recentAccessedPaths(tail []models.Message) []string {
	var rev []string
	for _, m := range slices.Backward(tail) {
		switch m.Role {
		case models.RoleNotice:
			continue
		case models.RoleToolResult:
			rev = appendBackward(rev, toolResultPaths(m))
		default:
			return uniqueChronological(rev)
		}
	}
	return uniqueChronological(rev)
}

// toolResultPaths returns the file a successful file tool read or changed, and
// the files a command created or changed. A command that failed may have
// changed files before it did, so its status does not matter.
// [LIMITATION] a command says what it changed and not what it read, so a file only read through the shell activates no rule.
func toolResultPaths(m models.Message) []string {
	res := m.ToolResult
	// [CONTRACT] Scratchpad reads/writes are ephemeral harness internals and never trigger path-scoped rules.
	if res == nil || res.Metadata[contract.MetaScratchpad] == "true" {
		return nil
	}
	var out []string
	if p := res.Metadata[contract.MetaPath]; p != "" && res.Status == models.ToolResultStatusOK {
		out = append(out, p)
	}
	var changed []contract.ChangedFile
	if raw := res.Metadata[contract.MetaChanged]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &changed)
	}
	for _, f := range changed {
		if f.Path != "" && !f.Deleted {
			out = append(out, f.Path)
		}
	}
	return out
}

// appendBackward appends paths to rev last first, since rev is read backward.
func appendBackward(rev, paths []string) []string {
	for _, p := range slices.Backward(paths) {
		rev = append(rev, p)
	}
	return rev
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
		applyPathRuleLetter(active, m)
	}
	return active
}

func applyPathRuleLetter(active map[string]bool, m models.Message) {
	if m.Role != models.RoleNotice || m.Notice == nil {
		return
	}
	switch m.Notice.Kind {
	case postoffice.LetterRulesActivated:
		for _, k := range contract.ActivatedRuleKeys(models.TextOf(m)) {
			active[k] = true
		}
	case postoffice.LetterRulesChanged:
		for _, k := range contract.RemovedRuleKeys(models.TextOf(m)) {
			delete(active, k)
		}
	}
}
