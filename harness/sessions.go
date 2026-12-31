package harness

import (
	"cmp"
	"context"
	"errors"
	"iter"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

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
	if !item.Running && h.shared && info.Runs > 0 && info.LastRun == nil {
		// [LIMITATION] while the store does not tell who writes it, a Session is shown at rest: the list only shows, and the next look asks again.
		_, item.Running, _ = h.writerIn(ctx, info.ID, look.instances)
	}
	if item.Running {
		item.Pause = cmp.Or(h.pauseOf(ctx, info.ID), h.runElsewhere(info.ID).pause)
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
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, info)
}

// infoOf is the list entry of a Session.
func (h *Harness) infoOf(info record.Info, f facts) contract.SessionInfo {
	elsewhere := h.runElsewhere(info.ID)
	return contract.SessionInfo{
		ID:          info.ID,
		Title:       cmp.Or(elsewhere.title, f.title),
		Workspace:   f.workspace,
		Parent:      f.parent,
		SpawnMode:   f.spawnMode,
		SpawnCall:   f.spawnCall,
		CollabGroup: f.collabGroup,
		NoSubagents: f.noSubagents,
		Locked:      f.takesNoMessages(),
		MCPOff:      f.mcpOff,
		Model:       f.model,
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

// newest reads the listLimit Sessions updated last, helpers among them: the
// work a person had done, and not what the list shows (listed).
func (h *Harness) newest(ctx context.Context) ([]record.Info, error) {
	page, err := h.runner.Sessions(ctx, store.ListQuery{Limit: listLimit})
	return page.Infos, err
}

// maxSessionPages bounds multi-page collection so search and listings cover
// thousands of sessions without unbounded memory or latency growth.
const maxSessionPages = 10

// listed returns non-helper conversations across up to maxSessionPages pages
// so search reaches history past the single-page limit while staying bounded.
func (h *Harness) listed(ctx context.Context) ([]contract.SessionInfo, error) {
	var all []contract.SessionInfo
	seen := map[string]bool{}
	seenCursors := map[string]bool{}
	cursor := ""
	for range maxSessionPages {
		list, err := h.collectSessionPage(ctx, sessionPageFilter{query: store.ListQuery{Limit: listLimit, Cursor: cursor}})
		if err != nil {
			return nil, err
		}
		for _, s := range list.Sessions {
			if !seen[s.ID] {
				seen[s.ID] = true
				all = append(all, s)
			}
		}
		if list.Next == "" || seenCursors[list.Next] {
			return all, nil
		}
		seenCursors[list.Next] = true
		cursor = list.Next
	}
	return all, nil
}

// listSessions answers GET RouteSessions. By default inline wait and background
// notify helpers are omitted so high-frequency spawned helpers never crowd real
// conversations out of the page; pass include_helpers=true to include them.
func (h *Harness) listSessions(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	filter := sessionPageFilter{query: query, includeHelpers: queryFlag(r, "include_helpers")}
	h.look(r.Context())
	list, err := h.collectSessionPage(r.Context(), filter)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, list)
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

// maxListWalks bounds how often allSessions goes back to the head of a list that
// was written to meanwhile.
const maxListWalks = 5

// errListMoves ends a look at every Session that found no moment to end at.
var errListMoves = errors.New("harness: the sessions are written to faster than they are listed")

// allSessions visits every stored Session: those of a desk in one page, and those
// of a shared store across pages. A page that cannot be read ends the walk with
// its error, so nobody takes a part for the whole.
//
// A Session that is written to between two pages moves to the head of the list and
// may be on neither page, so the head is read again, down to where it stood as the
// walk began. A Session may thus come twice, the second time as it is by then.
// [LIMITATION] the head goes by the clocks of those who write: a Session that an Instance whose clock is behind wrote to is passed over when it lands below the page that is read again, and so is one that is written to in both of two walks, first at the very time of the head.
func (h *Harness) allSessions(ctx context.Context) iter.Seq2[record.Info, error] {
	return func(yield func(record.Info, error) bool) {
		limit := listLimit
		if !h.shared {
			// The store of a desk looks at all of them for each page anyway.
			limit = math.MaxInt
		}
		var since time.Time
		for range maxListWalks {
			newest, pages, over := h.walkSessions(ctx, limit, since, yield)
			// One page is the list at one moment. More of them are settled when nothing was written to since the walk before began, which read as far down.
			if over || pages == 1 || !since.IsZero() && !newest.After(since) {
				return
			}
			since = newest
		}
		// [LIVENESS] a list that never stands still is not walked for good.
		yield(record.Info{}, errListMoves)
	}
}

// walkSessions visits the pages of the list from its head to the one that holds a
// Session last written to before since, or to the end. It returns when the Session
// at the head was written to and how many pages there were, and reports over when
// a page could not be read, which yield was told, or yield wants no more.
func (h *Harness) walkSessions(ctx context.Context, limit int, since time.Time, yield func(record.Info, error) bool) (newest time.Time, pages int, over bool) {
	query := store.ListQuery{Limit: limit}
	for {
		page, err := h.runner.Sessions(ctx, query)
		if err != nil {
			yield(record.Info{}, err)
			return newest, pages, true
		}
		pages++
		if pages == 1 && len(page.Infos) > 0 {
			newest = page.Infos[0].UpdatedAt
		}
		if slices.ContainsFunc(page.Infos, func(info record.Info) bool { return !yield(info, nil) }) {
			return newest, pages, true
		}
		if endOfWalk(page, since) {
			return newest, pages, false
		}
		query.Cursor = page.Next
	}
}

// endOfWalk reports whether the list ended or this page has passed the
// previous head. Read through ties so a move at the same time is visible.
func endOfWalk(page store.ListPage, since time.Time) bool {
	return page.Next == "" || len(page.Infos) > 0 && page.Infos[len(page.Infos)-1].UpdatedAt.Before(since)
}

func parseListQuery(r *http.Request) (store.ListQuery, error) {
	query := store.ListQuery{Limit: listLimit, Cursor: r.URL.Query().Get("cursor")}
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return query, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return store.ListQuery{}, models.ErrorOf(models.CodeInvalidArgument, "limit must be a positive integer")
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

// isNotFound reports whether err says a Session does not exist.
func isNotFound(err error) bool {
	return errors.Is(err, record.ErrNotFound) || models.IsCode(err, models.CodeNotFound)
}
