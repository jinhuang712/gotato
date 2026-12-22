package harness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strconv"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

const (
	// listLimit is the default and maximum page size for GET RouteSessions.
	listLimit = 500
	// maxSweepSessions is the maximum Sessions enumerated in a single
	// consistent page before local destructive sweeping aborts safely.
	maxSweepSessions = 10_000
	// maxCachedSessions bounds clean, idle entries retained in h.sessions.
	maxCachedSessions = 4096
)

var errIncompleteSweep = errors.New("harness: too many sessions for a consistent single-page sweep")

// cached returns a copy of the facts the cache holds of a Session.
// [CONCURRENCY] the copy is taken under mu, since a launch writes the facts while a tool of its Run reads them.
func (h *Harness) cached(id string) (f facts, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	held, ok := h.sessions[id]
	if !ok {
		return facts{}, false
	}
	return *held, true
}

// facts returns the facts of a Session, from the cache or the store.
func (h *Harness) facts(ctx context.Context, id string) (facts, error) {
	if f, ok := h.cached(id); ok {
		return f, nil
	}
	return h.refreshFacts(ctx, id)
}

// factsForMutation returns fresh facts from the store when this Instance does
// not hold an active Run on id and another Daemon may share the store or
// DataDir, preventing stale cache entries from overwriting peer mutations.
func (h *Harness) factsForMutation(ctx context.Context, id string) (facts, error) {
	if (h.multiInstance() || h.cfg.DataDir != "") && !h.isRunning(id) {
		return h.refreshFacts(ctx, id)
	}
	return h.facts(ctx, id)
}

// refreshFacts reads a Session's current facts from the store and updates the
// cache, so multi-instance mutations are never overwritten by stale memory.
func (h *Harness) refreshFacts(ctx context.Context, id string) (facts, error) {
	doc, err := h.runner.Record(ctx, id)
	if err != nil {
		return facts{}, fmt.Errorf("harness: read session %s: %w", id, err)
	}
	return h.remember(id, factsOfDoc(doc)), nil
}

// sessionInfo builds SessionInfo including remote-writer Running status, and
// the pause of a Run that goes here or in another Daemon.
func (h *Harness) sessionInfo(ctx context.Context, info record.Info, f facts, liveCache map[string]store.InstanceState) contract.SessionInfo {
	item := h.infoOf(info, f)
	if !item.Running && h.multiInstance() && info.Runs > 0 && info.LastRun == nil {
		_, item.Running = h.activeWriterCached(ctx, info.ID, liveCache)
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
	rec, err := h.openRecord(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	info := rec.Info()
	f := h.viewFacts(id, factsOfInfo(info))
	writeJSON(w, http.StatusOK, h.sessionInfo(r.Context(), info, f, nil))
}

// infoOf is the list entry of a Session.
func (h *Harness) infoOf(info record.Info, f facts) contract.SessionInfo {
	elsewhere := h.runElsewhere(info.ID)
	return contract.SessionInfo{
		ID:          info.ID,
		Title:       orDefault(elsewhere.title, f.shownTitle()),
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
		Running:     h.isRunning(info.ID) || h.isAdmitted(info.ID) || elsewhere.socket != "",
		Helpers:     h.orch.pendingReports(info.ID),
		Last:        lastOf(info),
		Metadata:    maps.Clone(f.meta),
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
	liveCache := map[string]store.InstanceState{}
	for len(list.Sessions) < query.Limit {
		need := query.Limit - len(list.Sessions)
		page, err := h.runner.Sessions(ctx, store.ListQuery{Limit: need, Cursor: query.Cursor})
		if err != nil {
			return contract.SessionList{}, err
		}
		for _, info := range page.Infos {
			f := h.viewFacts(info.ID, factsOfInfo(info))
			item := h.sessionInfo(ctx, info, f, liveCache)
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

// forEachSession visits every stored Session across pages.
func (h *Harness) forEachSession(ctx context.Context, fn func(record.Info)) {
	for query := (store.ListQuery{Limit: listLimit}); ; {
		page, err := h.runner.Sessions(ctx, query)
		if err != nil {
			return
		}
		for _, info := range page.Infos {
			fn(info)
		}
		if page.Next == "" {
			return
		}
		query.Cursor = page.Next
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
		used[factsOfInfo(info).filesOf(info.ID)] = true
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
	h.mu.Lock()
	active = make(map[string]bool, len(h.running))
	for id := range h.running {
		active[id] = true
	}
	h.mu.Unlock()
	return keep, active, nil
}

// createSession answers POST RouteSessions.
func (h *Harness) createSession(w http.ResponseWriter, r *http.Request) {
	var request contract.NewSession
	if !decode(w, r, &request) {
		return
	}
	workspace, err := h.resolveWorkspace(request.Workspace)
	if err != nil {
		writeError(w, err)
		return
	}
	metadata, err := createMetadata(request, workspace)
	if err != nil {
		writeError(w, err)
		return
	}
	agent, err := h.initialAgent(request.Model, request.Effort)
	if err != nil {
		writeError(w, err)
		return
	}
	if request.ID != "" {
		defer h.sessionLife.lock(request.ID)()
	}
	info, err := h.runner.CreateSession(r.Context(), host.CreateSessionRequest{
		ID:       request.ID,
		Agent:    agent,
		Metadata: metadata,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	f := h.resetFacts(info.ID, factsOfInfo(info))
	h.hub.send(contract.NoticeSessions)
	writeJSON(w, http.StatusCreated, h.infoOf(info, f))
}

func (h *Harness) initialAgent(model, effort string) (string, error) {
	setup := h.setup()
	chosen := setup.Default
	if model != "" || effort != "" {
		var err error
		chosen.Model, chosen.Effort, err = h.choose(setup, facts{}, contract.Prompt{Model: model, Effort: effort})
		// [CONTRACT] an explicit model or effort must be offered before the Session is created.
		if err != nil {
			return "", err
		}
	}
	return h.ensureProfile(chosen.Model, chosen.Effort)
}

func createMetadata(request contract.NewSession, workspace string) (map[string]string, error) {
	metadata := map[string]string{}
	for k, v := range request.Metadata {
		if isHarnessKey(k) {
			return nil, models.ErrorOf(models.CodeInvalidArgument, "harness: metadata key "+k+" is reserved")
		}
		metadata[k] = v
	}
	if workspace != "" {
		metadata[contract.SessionWorkspace] = workspace
	}
	if request.Parent != "" {
		metadata[contract.SessionParent] = request.Parent
	}
	if request.NoSubagents {
		metadata[contract.SessionNoSubagents] = "true"
	}
	return metadata, nil
}

// resolveWorkspace resolves a requested workspace through Config.ResolveWorkspace,
// or keeps it unchanged when no resolver is configured.
func (h *Harness) resolveWorkspace(asked string) (string, error) {
	if h.cfg.ResolveWorkspace == nil {
		return asked, nil
	}
	return h.cfg.ResolveWorkspace(asked)
}

// forget drops the cached facts of a deleted Session.
func (h *Harness) forget(id string) {
	h.unsettle(id)
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.sessions, id)
	delete(h.lastEnded, id)
	delete(h.stops, id)
	delete(h.closed, id)
}

// isNotFound reports whether err says a Session does not exist.
func isNotFound(err error) bool {
	return errors.Is(err, record.ErrNotFound) || models.IsCode(err, models.CodeNotFound)
}
