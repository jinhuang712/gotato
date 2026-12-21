package harness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// listLimit is how many Sessions GET RouteSessions lists.
const listLimit = 500

// facts is what the Harness keeps of a Session between reads of the store.
type facts struct {
	workspace string
	title     string
	parent    string
	model     string
	effort    string
	// reported is a title the Agent reported, or the person gave, that no
	// write has stored yet.
	reported string
	// byPerson says the person gave the title: the Agent's reports then
	// leave it as it is.
	byPerson bool
	// ran says a Run of the Session was admitted, so model wrote its replies.
	ran bool
	// stopped is the Session's last Run when it was stopped and its notice is
	// not in the Record.
	stopped models.RunID
	// versions are the encoded Versions of the Session's last Run.
	versions string
	// forked says the Session was forked and had no Run since, so its
	// metadata does not say what wrote the Messages above.
	forked bool
	// files is the folder of the Session's kept files, when it is not its own.
	files string
	// frozenMCP holds the upfront active MCP tool specs frozen for the Session
	// until compaction rebases them; mcpFrozen distinguishes an explicit empty
	// freeze (0 MCP servers at Turn 1) from a Session that has not frozen yet.
	frozenMCP      []frozenMCPTool
	mcpFrozen      bool
	mcpInStore     bool
	frozenMCPDirty bool
	// meta holds caller-supplied metadata keys outside runtime and harness keys.
	meta map[string]string
}

// filesOf is the folder of the kept files of the Session id.
func (f facts) filesOf(id string) string { return orDefault(f.files, id) }

// shownTitle is the title the list shows.
func (f facts) shownTitle() string { return orDefault(f.reported, f.title) }

// factsOf reads the facts of a Session from its metadata and the number of
// its Runs.
func factsOf(metadata map[string]string, runs int) facts {
	model, effort := parseProfile(metadata[agentKey])
	frozen, hasFrozen := parseFrozenMCP(metadata[contract.SessionMCPTools])
	return facts{
		ran:        runs > 0,
		workspace:  metadata[contract.SessionWorkspace],
		title:      metadata[contract.SessionTitle],
		parent:     metadata[contract.SessionParent],
		model:      model,
		effort:     effort,
		byPerson:   metadata[contract.SessionTitleBy] == contract.TitleByPerson,
		versions:   metadata[contract.SessionVersions],
		forked:     metadata[contract.SessionForked] != "",
		files:      metadata[contract.SessionFiles],
		frozenMCP:  frozen,
		mcpFrozen:  hasFrozen || runs > 0,
		mcpInStore: hasFrozen,
		meta:       callerMetadata(metadata),
	}
}

// isHarnessKey reports whether key is owned internally by the harness.
func isHarnessKey(key string) bool {
	switch key {
	case contract.SessionTitle, contract.SessionTitleBy, contract.SessionWorkspace, contract.SessionParent,
		contract.SessionVersions, contract.SessionForked, contract.SessionFiles, contract.SessionMCPTools:
		return true
	}
	return false
}

// isInternalHarnessKey reports whether key is internal state callers may not
// set directly on creation.
func isInternalHarnessKey(key string) bool {
	switch key {
	case contract.SessionTitleBy, contract.SessionVersions, contract.SessionForked, contract.SessionFiles, contract.SessionMCPTools:
		return true
	}
	return false
}

// callerMetadata returns the non-reserved, non-harness metadata entries, or
// nil when none exist.
func callerMetadata(metadata map[string]string) map[string]string {
	var out map[string]string
	for k, v := range metadata {
		if strings.HasPrefix(k, host.ReservedPrefix) || isHarnessKey(k) {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[k] = v
	}
	return out
}

func (f facts) pendingMetadata() map[string]string {
	var update map[string]string
	if f.reported != "" {
		update = f.titleMetadata(f.reported)
	}
	if f.frozenMCPDirty {
		if update == nil {
			update = map[string]string{}
		}
		update[contract.SessionMCPTools] = marshalFrozenMCP(f.frozenMCP)
	}
	return update
}

// titleMetadata is the metadata that stores title: with who gave it, when
// the person did.
func (f facts) titleMetadata(title string) map[string]string {
	update := map[string]string{contract.SessionTitle: title}
	if f.byPerson {
		update[contract.SessionTitleBy] = contract.TitleByPerson
	}
	return update
}

// remember caches the facts read from the store, keeping a pending local title
// unless the store already holds a newer person-authored or matching title.
func (h *Harness) remember(id string, f facts) facts {
	h.mu.Lock()
	defer h.mu.Unlock()
	if old, ok := h.sessions[id]; ok {
		if old.reported != "" && f.title != old.reported && (!f.byPerson || f.title == old.title) {
			f.reported = old.reported
		}
		f.byPerson = f.byPerson || old.byPerson
		f.ran = f.ran || old.ran
		if old.frozenMCPDirty || (old.mcpFrozen && !f.mcpInStore) {
			f.frozenMCP = slices.Clone(old.frozenMCP)
			f.mcpFrozen = old.mcpFrozen
			f.mcpInStore = old.mcpInStore
			f.frozenMCPDirty = old.frozenMCPDirty
		}
	}
	h.sessions[id] = &f
	return f
}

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
// not hold an active Run on id in multi-instance mode, preventing stale cache
// entries from overwriting mutations made on another Instance.
func (h *Harness) factsForMutation(ctx context.Context, id string) (facts, error) {
	if h.multiInstance() && !h.isRunning(id) {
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
	return h.remember(id, factsOf(doc.Metadata, len(doc.Runs))), nil
}

// infoOf is the list entry of a Session.
func (h *Harness) infoOf(info record.Info, f facts) contract.SessionInfo {
	elsewhere := h.runElsewhere(info.ID)
	return contract.SessionInfo{
		ID:        info.ID,
		Title:     orDefault(elsewhere.title, f.shownTitle()),
		Workspace: f.workspace,
		Parent:    f.parent,
		Model:     h.shownModel(f.model),
		Effort:    f.effort,
		CreatedAt: info.CreatedAt,
		UpdatedAt: info.UpdatedAt,
		Messages:  info.Messages,
		Running:   h.isRunning(info.ID) || elsewhere.socket != "",
		Last:      lastOf(info),
		Metadata:  maps.Clone(f.meta),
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

// listSessions answers GET RouteSessions.
func (h *Harness) listSessions(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r)
	if err != nil {
		writeError(w, err)
		return
	}
	h.look(r.Context())
	page, err := h.runner.Sessions(r.Context(), query)
	if err != nil {
		writeError(w, err)
		return
	}
	list := contract.SessionList{
		Sessions: make([]contract.SessionInfo, 0, len(page.Infos)),
		Next:     page.Next,
	}
	for _, info := range page.Infos {
		f := h.remember(info.ID, factsOf(info.Metadata, info.Runs))
		item := h.infoOf(info, f)
		if !item.Running && h.multiInstance() && info.Runs > 0 && info.LastRun == nil {
			_, item.Running = h.activeWriter(r.Context(), info.ID)
		}
		list.Sessions = append(list.Sessions, item)
	}
	writeJSON(w, http.StatusOK, list)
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
	query.Limit = n
	return query, nil
}

// filesInUse returns the folders of kept files that the stored Sessions use.
func (h *Harness) filesInUse(ctx context.Context) (map[string]bool, error) {
	used := map[string]bool{}
	for query := (store.ListQuery{Limit: listLimit}); ; {
		page, err := h.runner.Sessions(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, info := range page.Infos {
			used[factsOf(info.Metadata, info.Runs).filesOf(info.ID)] = true
		}
		if page.Next == "" {
			return used, nil
		}
		query.Cursor = page.Next
	}
}

// scratchSessions returns all existing Session IDs and those with a Run in
// flight, so Scratchpad sweeping removes only orphans or idle stale folders.
func (h *Harness) scratchSessions(ctx context.Context) (keep, active map[string]bool, err error) {
	keep = map[string]bool{}
	for query := (store.ListQuery{Limit: listLimit}); ; {
		page, err := h.runner.Sessions(ctx, query)
		if err != nil {
			return nil, nil, err
		}
		for _, info := range page.Infos {
			keep[info.ID] = true
		}
		if page.Next == "" {
			break
		}
		query.Cursor = page.Next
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
	info, err := h.runner.CreateSession(r.Context(), host.CreateSessionRequest{
		ID:       request.ID,
		Agent:    agent,
		Metadata: metadata,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	f := h.remember(info.ID, factsOf(info.Metadata, info.Runs))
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
		if isInternalHarnessKey(k) {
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
