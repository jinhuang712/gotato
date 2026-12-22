package harness

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// forkTitle follows the title of a forked Session, so the list tells it from
// the one it was forked from.
const forkTitle = " (fork)"

// staleNotices are the kinds of notice written for one Run that say nothing
// true once the Session goes on from before it: each is written anew for the
// Run that comes instead.
var staleNotices = []string{
	postoffice.NoticeModelChanged,
	postoffice.NoticeWorkspaceContext,
	postoffice.NoticeRulesChanged,
	postoffice.NoticeRulesActivated,
	postoffice.NoticeSkillChanged,
	postoffice.NoticeMCPChanged,
	postoffice.NoticeToolDisabled,
	postoffice.NoticeToolEnabled,
}

// fork answers POST RouteFork.
func (h *Harness) fork(w http.ResponseWriter, r *http.Request) {
	var request contract.Fork
	if !decode(w, r, &request) {
		return
	}
	info, err := h.forkSession(r.Context(), r.PathValue("id"), request)
	if err != nil {
		writeError(w, err)
		return
	}
	f := h.resetFacts(info.ID, factsOfInfo(info))
	h.hub.send(contract.NoticeSessions)
	writeJSON(w, http.StatusCreated, h.infoOf(info, f))
}

// forkSession makes a Session of its own from a copy of the history of id, as
// it stood before req.Before, through Entry req.At, or as it stands when both
// are unset. Optional Workspace and Title override the inherited values.
// The model of its next Run is told that what the tools changed after the cut
// point stays changed.
func (h *Harness) forkSession(ctx context.Context, id string, req contract.Fork) (record.Info, error) {
	workspace, title, err := h.validateFork(req)
	if err != nil {
		return record.Info{}, err
	}
	h.settle(ctx, id)
	f, err := h.factsForMutation(ctx, id)
	if err != nil {
		return record.Info{}, err
	}
	metadata := forkMetadata(f, forkTarget{
		id:         id,
		workspace:  workspace,
		title:      title,
		detach:     req.DetachWorkspace,
		historical: req.Before != "" || req.At != 0,
	})
	if f.noSubagents || req.NoSubagents {
		metadata[contract.SessionNoSubagents] = "true"
	}
	info, err := h.runner.Fork(ctx, host.ForkRequest{
		SessionID:   id,
		Before:      models.MessageID(req.Before),
		At:          req.At,
		Clone:       true,
		DropNotices: staleNotices,
		Metadata:    metadata,
	})
	if err != nil || (req.Before == "" && req.At == 0) {
		return info, err
	}
	h.sendForkRewoundNotice(ctx, id, info.ID, req)
	return info, nil
}

func (h *Harness) sendForkRewoundNotice(ctx context.Context, parentID, childID string, req contract.Fork) {
	events, err := h.runner.Events(ctx, parentID)
	if err != nil {
		// [LIMITATION] a failure reading parent events after the fork exists leaves the rewound notice unsent.
		return
	}
	kept := req.At
	if req.Before != "" {
		kept = sentAs(events, models.MessageID(req.Before)).Number
	}
	if kept == 0 {
		return
	}
	if letter, changed := postoffice.SessionRewound(childID, kept, waitingAt(events, kept), events); changed {
		// [LIMITATION] a letter the runtime refuses is dropped: the fork exists already.
		_ = h.office.Send(ctx, letter)
	}
}

func (h *Harness) validateFork(req contract.Fork) (workspace, title string, err error) {
	if req.Before != "" && req.At != 0 {
		// [CONTRACT] a fork names at most one cut point: before or at.
		return "", "", models.ErrorOf(models.CodeInvalidArgument, "harness: fork takes before or at, not both")
	}
	if req.Title != "" {
		title = strings.TrimSpace(req.Title)
		if title == "" {
			return "", "", models.ErrorOf(models.CodeInvalidArgument, "harness: the title is blank")
		}
	}
	if req.DetachWorkspace && req.Workspace != "" {
		return "", "", models.ErrorOf(models.CodeInvalidArgument, "harness: fork cannot set both workspace and detach_workspace")
	}
	if req.Workspace != "" {
		workspace, err = h.resolveWorkspace(req.Workspace)
		if err != nil {
			return "", "", err
		}
	}
	return workspace, title, nil
}

type forkTarget struct {
	id, workspace, title string
	detach, historical   bool
}

func forkMetadata(f facts, target forkTarget) map[string]string {
	metadata := map[string]string{}
	maps.Copy(metadata, f.meta)
	if target.title != "" {
		metadata[contract.SessionTitle] = target.title
		metadata[contract.SessionTitleBy] = contract.TitleByPerson
	} else if shown := f.shownTitle(); shown != "" {
		maps.Copy(metadata, f.titleMetadata(strings.TrimSuffix(shown, forkTitle)+forkTitle))
	}
	switch {
	case target.detach:
		metadata[contract.SessionWorkspace] = ""
	case target.workspace != "":
		metadata[contract.SessionWorkspace] = target.workspace
	case target.historical:
		// [CONTRACT] historical forks inherit the parent's current binding (including empty when detached) rather than an obsolete pre-detach workspace.
		metadata[contract.SessionWorkspace] = f.workspace
	}
	metadata[contract.SessionForked], metadata[contract.SessionFiles] = "true", f.filesOf(target.id)
	// [CONTRACT] only flush an unstored local remember freeze on whole-history clones; historical forks preserve the freeze at the cut point.
	if !target.historical && f.rememberDirty && f.rememberFrozen != "" {
		metadata[contract.SessionRememberTool] = f.rememberFrozen
	}
	// [CONTRACT] A human-initiated fork starts as a clean top-level Session without inherited helper lineage or stop marks.
	metadata[contract.SessionParent] = ""
	metadata[contract.SessionCollabGroup] = ""
	metadata[contract.SessionSpawnMode] = ""
	metadata[contract.SessionSpawnDepth] = ""
	metadata[contract.SessionSpawnCall] = ""
	metadata[contract.SessionSpawnOutput] = ""
	metadata[contract.SessionNotified] = ""
	metadata[contract.SessionHumanStopped] = ""
	metadata[scopeLeaseKey] = ""
	return metadata
}

// waitingAt returns the notices that waited at the Event numbered at.
func waitingAt(events []core.Event, at uint64) []core.PendingNotice {
	var waiting []core.PendingNotice
	for _, event := range events {
		if event.Head().Number > at {
			break
		}
		switch e := event.(type) {
		case core.NoticeQueued:
			waiting = append(waiting, core.PendingNotice{MessageID: e.MessageID, Kind: e.NoticeKind, Source: e.Source, Text: e.Text, Number: e.Number})
		case core.NoticeCommitted:
			waiting = slices.DeleteFunc(waiting, func(n core.PendingNotice) bool { return n.Number == e.Queued })
		case core.SessionRewound:
			waiting = slices.Clone(e.Notices)
		}
	}
	return waiting
}

// noteFork writes the notices of the first Run of a forked Session, which is
// about to start on model with text, and returns the encoded Versions the
// Messages above were written with. The metadata was copied from the Run that
// the fork left out, so who wrote what is read from the Record. A fork with
// nothing above is named after text, as a new Session is.
func (h *Harness) noteFork(ctx context.Context, id, model, text string) (given string, err error) {
	doc, err := h.runner.Record(ctx, id)
	if err != nil {
		return "", err
	}
	events, err := h.runner.Events(ctx, id)
	if err != nil {
		return "", err
	}
	if len(doc.Messages) == 0 {
		h.resetMCPFreeze(id)
		h.resetRememberFreeze(id)
		h.nameAfter(id, text)
	}
	wrote, given := writtenAbove(doc.Messages, events)
	if letter, changed := postoffice.ModelChanged(id, wrote, model); changed {
		if err := h.office.Send(ctx, letter); err != nil {
			return "", err
		}
	}
	return given, nil
}

// nameAfter gives the Session the first line of text for its title, unless the
// person gave it one.
func (h *Harness) nameAfter(id, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f := h.sessions[id]; f != nil && !f.byPerson {
		f.reported = firstLine(text)
	}
}
