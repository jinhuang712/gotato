package harness

import (
	"context"
	"errors"
	"iter"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

const (
	// listLimit is the default and maximum page size for GET RouteSessions.
	listLimit = 500
	// maxSweepSessions is the maximum Sessions enumerated in a single
	// consistent page before local destructive sweeping aborts safely.
	maxSweepSessions = 10_000
)

var errIncompleteSweep = errors.New("harness: too many sessions for a consistent single-page sweep")

// sessionLook is what one reading of the stored Sessions goes by: asOf is how far
// the facts kept here had got when it began, so what was noted since is newer.
type sessionLook struct {
	asOf      uint64
	instances *instanceLook
}

// newSessionLook begins a look; the Sessions are read after it.
func (h *Harness) newSessionLook() sessionLook {
	return sessionLook{asOf: h.sessions.changesSoFar(), instances: h.newInstanceLook()}
}

// sessionInfo builds SessionInfo including remote-writer Running status, and
// the pause of a Run that goes here or in another Daemon.
func (h *Harness) sessionInfo(ctx context.Context, info record.Info, look sessionLook) contract.SessionInfo {
	item := h.infoOf(info, h.sessions.view(info.ID, h.factsOfInfo(info), look.asOf))
	if !item.Running && h.multiInstance() && info.Runs > 0 && info.LastRun == nil {
		// [LIMITATION] while the store does not tell who writes it, a Session is shown at rest: the list only shows, and the next look asks again.
		_, item.Running, _ = h.writerIn(ctx, info.ID, look.instances)
	}
	if item.Running {
		item.Pause = orDefault(h.pauseOf(ctx, info.ID), h.runElsewhere(info.ID).pause)
	}
	return item
}

// getSession answers GET RouteSession with a single Session's metadata and
// current Running status without scanning all Sessions.
func (h *Harness) getSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.look(r.Context())
	info, err := h.readSessionInfo(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// infoOf is the list entry of a Session.
func (h *Harness) infoOf(info record.Info, f facts) contract.SessionInfo {
	elsewhere := h.runElsewhere(info.ID)
	return contract.SessionInfo{
		ID:          info.ID,
		Title:       orDefault(elsewhere.title, f.title),
		Workspace:   f.workspace,
		Parent:      f.parent,
		SpawnMode:   f.spawnMode,
		CollabGroup: f.collabGroup,
		NoSubagents: f.noSubagents,
		MCPOff:      f.mcpOff,
		Model:       h.shownModel(f.model),
		Effort:      f.effort,
		CreatedAt:   info.CreatedAt,
		UpdatedAt:   info.UpdatedAt,
		Messages:    info.Messages,
		Running:     h.isAdmitted(info.ID) || elsewhere.socket != "",
		Helpers:     h.reports.pending(info.ID),
		Last:        lastOf(info),
		Metadata:    maps.Clone(f.callers),
	}
}

// lastOf is how the last Run of a Session ended, as its stored header says.
func lastOf(info record.Info) *contract.LastRun {
	run := info.LastRun
	if run == nil {
		return nil
	}
	return &contract.LastRun{Status: string(run.Status), StartedAt: run.StartedAt, EndedAt: run.EndedAt, Reply: info.LastReply, Error: run.Error}
}

// newest lists the listLimit Sessions updated last.
func (h *Harness) newest(ctx context.Context) ([]record.Info, error) {
	page, err := h.runner.Sessions(ctx, store.ListQuery{Limit: listLimit})
	return page.Infos, err
}

// listSessions answers GET RouteSessions. By default inline wait and background
// notify helpers are omitted so high-frequency spawned helpers never crowd real
// conversations out of the page; pass include_helpers=true to include them.
func (h *Harness) listSessions(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r)
	if err != nil {
		writeError(w, err)
		return
	}
	filter := sessionPageFilter{query: query, includeHelpers: r.URL.Query().Get("include_helpers") == "true"}
	h.look(r.Context())
	list, err := h.collectSessionPage(r.Context(), filter)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type sessionPageFilter struct {
	query          store.ListQuery
	includeHelpers bool
}

func (h *Harness) collectSessionPage(ctx context.Context, filter sessionPageFilter) (contract.SessionList, error) {
	query := filter.query
	list := contract.SessionList{Sessions: make([]contract.SessionInfo, 0, min(query.Limit, listLimit))}
	for len(list.Sessions) < query.Limit {
		need := query.Limit - len(list.Sessions)
		look := h.newSessionLook()
		page, err := h.runner.Sessions(ctx, store.ListQuery{Limit: need, Cursor: query.Cursor})
		if err != nil {
			return contract.SessionList{}, err
		}
		for _, info := range page.Infos {
			item := h.sessionInfo(ctx, info, look)
			if !filter.includeHelpers && item.IsHelper() {
				continue
			}
			list.Sessions = append(list.Sessions, item)
		}
		list.Next = page.Next
		if page.Next == "" {
			break
		}
		query.Cursor = page.Next
	}
	return list, nil
}

// allSessions visits every stored Session, across pages. A page that cannot be
// read ends the walk with its error, so nobody takes a part for the whole.
func (h *Harness) allSessions(ctx context.Context) iter.Seq2[record.Info, error] {
	return func(yield func(record.Info, error) bool) {
		query := store.ListQuery{Limit: listLimit}
		for more := true; more; more = query.Cursor != "" {
			page, err := h.runner.Sessions(ctx, query)
			if err != nil {
				yield(record.Info{}, err)
				return
			}
			stopped := slices.ContainsFunc(page.Infos, func(info record.Info) bool { return !yield(info, nil) })
			if stopped {
				return
			}
			query.Cursor = page.Next
		}
	}
}

func parseListQuery(r *http.Request) (store.ListQuery, error) {
	query := store.ListQuery{Limit: listLimit, Cursor: r.URL.Query().Get("cursor")}
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return query, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return store.ListQuery{}, models.ErrorOf(models.CodeInvalidArgument, "harness: limit must be a positive integer")
	}
	query.Limit = min(n, listLimit)
	return query, nil
}

// allSessionsForSweep returns a single-page consistent snapshot of all stored
// Sessions. When Next is non-empty, pagination could skip Sessions updated
// mid-scan, so destructive local sweeping aborts instead of risking data loss.
func (h *Harness) allSessionsForSweep(ctx context.Context) ([]record.Info, error) {
	page, err := h.runner.Sessions(ctx, store.ListQuery{Limit: maxSweepSessions})
	if err != nil {
		return nil, err
	}
	if page.Next != "" {
		return nil, errIncompleteSweep
	}
	return page.Infos, nil
}

// filesInUse returns the folders of kept files that the stored Sessions use.
func (h *Harness) filesInUse(ctx context.Context) (map[string]bool, error) {
	infos, err := h.allSessionsForSweep(ctx)
	if err != nil {
		return nil, err
	}
	used := make(map[string]bool, len(infos))
	for _, info := range infos {
		used[h.factsOfInfo(info).filesOf(info.ID)] = true
	}
	return used, nil
}

// scratchSessions returns all existing Session IDs and those with a Run in
// flight, so Scratchpad sweeping removes only orphans or idle stale folders.
func (h *Harness) scratchSessions(ctx context.Context) (keep, active map[string]bool, err error) {
	infos, err := h.allSessionsForSweep(ctx)
	if err != nil {
		return nil, nil, err
	}
	keep = make(map[string]bool, len(infos))
	for _, info := range infos {
		keep[info.ID] = true
	}
	active = map[string]bool{}
	for _, id := range h.sessions.admittedIDs() {
		active[id] = true
	}
	return keep, active, nil
}

// isNotFound reports whether err says a Session does not exist.
func isNotFound(err error) bool {
	return errors.Is(err, record.ErrNotFound) || models.IsCode(err, models.CodeNotFound)
}
