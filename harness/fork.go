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

// fork answers POST RouteFork.
func (h *Harness) fork(w http.ResponseWriter, r *http.Request) {
	var request contract.Fork
	if !DecodeJSON(w, r, &request) {
		return
	}
	info, err := h.forkSession(r.Context(), r.PathValue("id"), request)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, h.infoOf(info, h.sessionMade(info)))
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
	f, err := h.factsNow(ctx, id)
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
		DropNotices: postoffice.OfOneRun(),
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

// startOfFork is the metadata with which every fork of the Session id begins,
// whoever makes it: over what a fork takes from the Record.
func startOfFork(id string, f facts) map[string]string {
	metadata := map[string]string{
		contract.SessionForked: metadataTrue,
		// [CONTRACT] the Messages above name the files in the folder of id.
		contract.SessionFiles: f.filesOf(id),
		// [CONTRACT] a historical fork has the servers that are off now, not those that were off then.
		contract.SessionMCPOff: joinServers(f.mcpOff),
	}
	// [CONTRACT] what id was as a helper, its stop and its Run are not of the fork: a helper marked as one that reported would never report.
	for key, without := range harnessKeys {
		if without {
			metadata[key] = ""
		}
	}
	return metadata
}

// forkMetadata is the metadata of a fork that a person makes: a conversation of
// its own.
func forkMetadata(f facts, target forkTarget) map[string]string {
	metadata := startOfFork(target.id, f)
	maps.Copy(metadata, f.callers)
	if target.title != "" {
		metadata[contract.SessionTitle] = target.title
		metadata[contract.SessionTitleBy] = contract.TitleByPerson
	} else if f.title != "" {
		maps.Copy(metadata, f.titleMetadata(strings.TrimSuffix(f.title, forkTitle)+forkTitle))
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
		h.nameAfter(id, text)
	}
	wrote, given := writtenAbove(doc.Messages, events)
	if err := h.noteModelChange(ctx, id, wrote, model); err != nil {
		return "", err
	}
	return given, nil
}
