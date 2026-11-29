package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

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
	// reported is a title the Agent reported that no Run has stored yet.
	reported string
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
	}
}

// remember caches the facts read from the store, keeping a reported title.
func (h *Harness) remember(id string, f facts) facts {
	h.mu.Lock()
	defer h.mu.Unlock()
	if old, ok := h.sessions[id]; ok {
		f.reported = old.reported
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
		Model:     f.model,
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
	info, err := h.runner.CreateSession(r.Context(), host.CreateSessionRequest{
		Agent:    profileName(h.defaultModel, h.defaultEffort),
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

// titleWriter is the Instance name the Harness stores a reported title
// under, apart from the Runner's own.
const titleWriter = "desktop-title"

// storeTitle writes the title the Agent reported into the Session's
// metadata once its Run has ended, so the title outlives the Daemon. It
// changes nothing when no title was reported or the write is refused: the
// next Run then stores the title with its first write.
func (h *Harness) storeTitle(id string) {
	h.mu.Lock()
	f, ok := h.sessions[id]
	title := ""
	if ok && f.reported != f.title {
		title = f.reported
	}
	h.mu.Unlock()
	if title == "" {
		return
	}
	ctx := context.WithoutCancel(h.ctx)
	writer, err := store.OpenWriter(ctx, h.records, id, titleWriter)
	if err != nil {
		return
	}
	writer.Record().Set(contract.SessionTitle, title)
	if err := writer.Release(ctx); err != nil {
		return
	}
	h.mu.Lock()
	if f, ok := h.sessions[id]; ok && f.reported == title {
		f.title = title
	}
	h.mu.Unlock()
}
