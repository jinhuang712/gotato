package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/host"
	"github.com/jinhuang712/gotato/record"
	"github.com/jinhuang712/gotato/store"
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
}

// shownTitle is the title the list shows.
func (f facts) shownTitle() string { return orDefault(f.reported, f.title) }

// factsOf reads the facts of a Session from its metadata.
func factsOf(metadata map[string]string) facts {
	model, effort := parseProfile(metadata[agentKey])
	return facts{
		workspace: metadata[contract.SessionWorkspace],
		title:     metadata[contract.SessionTitle],
		parent:    metadata[contract.SessionParent],
		model:     model,
		effort:    effort,
		byPerson:  metadata[contract.SessionTitleBy] == contract.TitleByPerson,
	}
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
	}
	h.sessions[id] = &f
	return f
}

// facts returns the facts of a Session, from the cache or the store.
func (h *Harness) facts(ctx context.Context, id string) (facts, error) {
	h.mu.Lock()
	cached, ok := h.sessions[id]
	h.mu.Unlock()
	if ok {
		return *cached, nil
	}
	rec, err := store.Open(ctx, h.records, id)
	if err != nil {
		return facts{}, fmt.Errorf("harness: read session %s: %w", id, err)
	}
	return h.remember(id, factsOf(rec.Metadata())), nil
}

// infoOf is the list entry of a Session.
func (h *Harness) infoOf(info record.Info, f facts) contract.SessionInfo {
	h.mu.Lock()
	running := h.running[info.ID]
	h.mu.Unlock()
	return contract.SessionInfo{
		ID:        info.ID,
		Title:     f.shownTitle(),
		Workspace: f.workspace,
		Parent:    f.parent,
		Model:     h.shownModel(f.model),
		Effort:    f.effort,
		CreatedAt: info.CreatedAt,
		UpdatedAt: info.UpdatedAt,
		Messages:  info.Messages,
		Running:   running,
	}
}

// listSessions answers GET RouteSessions.
func (h *Harness) listSessions(w http.ResponseWriter, r *http.Request) {
	page, err := h.runner.Sessions(r.Context(), store.ListQuery{Limit: listLimit})
	if err != nil {
		writeError(w, err)
		return
	}
	list := contract.SessionList{Sessions: make([]contract.SessionInfo, 0, len(page.Infos))}
	for _, info := range page.Infos {
		f := h.remember(info.ID, factsOf(info.Metadata))
		list.Sessions = append(list.Sessions, h.infoOf(info, f))
	}
	writeJSON(w, http.StatusOK, list)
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
	chosen := h.setup().Default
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
	f := h.remember(info.ID, factsOf(info.Metadata))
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
		return "", gotato.ErrorOf(gotato.CodeInvalidArgument, "harness: workspace "+asked+" is not a path")
	}
	stat, err := os.Stat(workspace)
	// [CONTRACT] a Session's tools work in a directory that exists.
	if err != nil || !stat.IsDir() {
		return "", gotato.ErrorOf(gotato.CodeInvalidArgument, "harness: workspace "+workspace+" is not a directory")
	}
	return workspace, nil
}

// forget drops the cached facts of a deleted Session.
func (h *Harness) forget(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.sessions, id)
}

// isNotFound reports whether err says a Session does not exist.
func isNotFound(err error) bool {
	return errors.Is(err, record.ErrNotFound) || gotato.IsCode(err, gotato.CodeNotFound)
}

// titleWriter is the Instance name the Harness stores a title under, apart
// from the Runner's own.
const titleWriter = "desktop-title"

// storeTitle writes the title the Agent reported or the person gave into
// the Session's metadata once its Run has ended, so the title outlives the
// Daemon. It changes nothing when no title waits or the write is refused:
// the next Run then stores the title with its first write.
func (h *Harness) storeTitle(id string) {
	h.mu.Lock()
	f, ok := h.sessions[id]
	var update map[string]string
	if ok && f.reported != "" && f.reported != f.title {
		update = f.titleMetadata(f.reported)
	}
	h.mu.Unlock()
	if update == nil {
		return
	}
	if h.writeMetadata(id, update) != nil {
		return
	}
	h.stored(id, update[contract.SessionTitle])
}

// writeMetadata writes metadata into a Session that no Run holds.
func (h *Harness) writeMetadata(id string, update map[string]string) error {
	ctx := context.WithoutCancel(h.ctx)
	// [WORKAROUND] the runtime has no way to write a Session's metadata outside a Run; the detour goes when it has one.
	writer, err := store.OpenWriter(ctx, h.records, id, titleWriter)
	if err != nil {
		return fmt.Errorf("harness: open session %s to write its title: %w", id, err)
	}
	for key, value := range update {
		writer.Record().Set(key, value)
	}
	if err := writer.Release(ctx); err != nil {
		return fmt.Errorf("harness: write the title of session %s: %w", id, err)
	}
	return nil
}

// stored notes that title is the stored title of the Session.
func (h *Harness) stored(id, title string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f, ok := h.sessions[id]; ok && f.reported == title {
		f.title, f.reported = title, ""
	}
}

// rename answers POST RouteTitle: it keeps the title the person gave. With
// no Run in flight it stores it at once; a Run in flight stores it as it
// ends. Either way the list shows it at once.
func (h *Harness) rename(w http.ResponseWriter, r *http.Request) {
	var request contract.Rename
	if !decode(w, r, &request) {
		return
	}
	id, title := r.PathValue("id"), strings.TrimSpace(request.Title)
	if title == "" {
		writeError(w, gotato.ErrorOf(gotato.CodeInvalidArgument, "harness: the title is blank"))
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
	if _, err := h.reserve(id); err == nil {
		// [CONCURRENCY] the reservation keeps a Run from claiming the Session while the title is written.
		h.storeTitle(id)
		h.unreserve(id)
		h.runs.Done()
	}
	h.hub.send(contract.NoticeSessions)
	w.WriteHeader(http.StatusNoContent)
}
