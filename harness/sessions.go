package harness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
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
	}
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

// remember caches the facts read from the store, keeping a reported title.
func (h *Harness) remember(id string, f facts) facts {
	h.mu.Lock()
	defer h.mu.Unlock()
	if old, ok := h.sessions[id]; ok {
		f.reported = old.reported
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
	h.look(r.Context())
	infos, err := h.newest(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	list := contract.SessionList{Sessions: make([]contract.SessionInfo, 0, len(infos))}
	for _, info := range infos {
		f := h.remember(info.ID, factsOf(info.Metadata, info.Runs))
		list.Sessions = append(list.Sessions, h.infoOf(info, f))
	}
	writeJSON(w, http.StatusOK, list)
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
	workspace, err := workspaceOf(request.Workspace)
	if err != nil {
		writeError(w, err)
		return
	}
	metadata := map[string]string{contract.SessionWorkspace: workspace}
	if request.Parent != "" {
		metadata[contract.SessionParent] = request.Parent
	}
	setup := h.setup()
	chosen := setup.Default
	if request.Model != "" || request.Effort != "" {
		chosen.Model, chosen.Effort, err = h.choose(setup, facts{}, contract.Prompt{Model: request.Model, Effort: request.Effort})
		// [CONTRACT] an explicit model or effort must be offered before the Session is created.
		if err != nil {
			writeError(w, err)
			return
		}
	}
	agent, err := h.ensureProfile(chosen.Model, chosen.Effort)
	if err != nil {
		writeError(w, err)
		return
	}
	info, err := h.runner.CreateSession(r.Context(), host.CreateSessionRequest{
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

// workspaceOf is the cleaned, absolute workspace a new Session names: an
// existing directory, or the home directory when it names none.
func workspaceOf(asked string) (string, error) {
	if asked == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("harness: find the home directory: %w", err)
		}
		asked = home
	}
	workspace, err := filepath.Abs(asked)
	if err != nil {
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: workspace "+asked+" is not a path")
	}
	stat, err := os.Stat(workspace)
	// [CONTRACT] a Session's tools work in a directory that exists.
	if err != nil || !stat.IsDir() {
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: workspace "+workspace+" is not a directory")
	}
	return workspace, nil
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

// storeTitle writes a pending title into the Session's metadata, including
// during a Run. A refused write leaves the title pending for another attempt.
func (h *Harness) storeTitle(id string) {
	h.titleMu.Lock()
	defer h.titleMu.Unlock()
	h.mu.Lock()
	f, ok := h.sessions[id]
	var update map[string]string
	if ok {
		update = f.pendingMetadata()
	}
	h.mu.Unlock()
	if update == nil {
		return
	}
	if h.writeMetadata(id, update) != nil {
		return
	}
	h.stored(id, update)
}

// storeTitlesLeft writes the titles that wait into the store, once the Runner
// is closed and holds no Session.
func (h *Harness) storeTitlesLeft(ctx context.Context) error {
	h.titleMu.Lock()
	defer h.titleMu.Unlock()
	h.mu.Lock()
	left := map[string]map[string]string{}
	for id, f := range h.sessions {
		if update := f.pendingMetadata(); update != nil {
			left[id] = update
		}
	}
	h.mu.Unlock()
	var errs []error
	for id, update := range left {
		// [WORKAROUND] a draining Runner refuses metadata writes; remove this once it can save pending titles during shutdown.
		err := h.takeOver(ctx, id, func(rec *record.Record) {
			for _, key := range slices.Sorted(maps.Keys(update)) {
				rec.Set(key, update[key])
			}
		})
		if err == nil {
			h.stored(id, update)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// writeMetadata writes a title through the Runner, even if the watch was canceled.
func (h *Harness) writeMetadata(id string, update map[string]string) error {
	if err := h.runner.SetMetadata(context.WithoutCancel(h.ctx), id, update); err != nil {
		return fmt.Errorf("harness: write the title of session %s: %w", id, err)
	}
	return nil
}

// stored notes that the title and frozen MCP specs of wrote are stored.
func (h *Harness) stored(id string, wrote map[string]string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f, ok := h.sessions[id]
	if !ok {
		return
	}
	if raw, has := wrote[contract.SessionMCPTools]; has && marshalFrozenMCP(f.frozenMCP) == raw {
		f.frozenMCPDirty = false
		f.mcpInStore = true
	}
	title, hasTitle := wrote[contract.SessionTitle]
	// [DATA-LOSS] a write of the Agent's title that ends after the person renamed to the same title leaves the person's to store, with who gave it.
	if !hasTitle || f.reported != title || f.byPerson && wrote[contract.SessionTitleBy] != contract.TitleByPerson {
		return
	}
	f.title, f.reported = title, ""
}

// rename answers POST RouteTitle: it shows and stores the person's title,
// including during a Run.
func (h *Harness) rename(w http.ResponseWriter, r *http.Request) {
	var request contract.Rename
	if !decode(w, r, &request) {
		return
	}
	id, title := r.PathValue("id"), strings.TrimSpace(request.Title)
	if title == "" {
		writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: the title is blank"))
		return
	}
	h.settle(r.Context(), id)
	f, err := h.facts(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	f.byPerson, f.reported = true, title
	h.mu.Lock()
	h.sessions[id] = &f
	h.mu.Unlock()
	h.storeTitle(id)
	h.hub.send(contract.NoticeSessions)
	w.WriteHeader(http.StatusNoContent)
}
