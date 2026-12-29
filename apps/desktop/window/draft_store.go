package window

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// draftsFile holds unsent per-conversation drafts beside window.json.
	draftsFile = "drafts.json"
	// draftsFileMode keeps unsent draft text private to the owner.
	draftsFileMode = 0o600
	draftsVersion  = 1
	// maxSavedDrafts caps persisted conversations by most-recent edit time.
	maxSavedDrafts = 100
	// maxPersistedImageBytes and maxPersistedTotalBytes bound pasted image bytes
	// stored on disk so drafts.json stays small and fast across restarts.
	maxPersistedImageBytes = 512 << 10
	maxPersistedTotalBytes = 2 << 20
	// draftSaveDelay debounces disk writes while the person types.
	draftSaveDelay = 600 * time.Millisecond
)

// savedDraft holds one conversation's unsent composer state while another
// conversation is open.
type savedDraft struct {
	text     string
	files    map[string]handed
	back     goingBack
	regained string
	updated  time.Time
}

func (s savedDraft) empty() bool {
	return strings.TrimSpace(s.text) == "" && len(s.files) == 0 && s.back.key == "" && strings.TrimSpace(s.back.kept) == ""
}

type persistedDraft struct {
	ID         string                `json:"id,omitempty"`
	Why        string                `json:"why,omitempty"`
	PendingPID int                   `json:"pending_pid,omitempty"`
	Text       string                `json:"text"`
	Files      []contract.Attachment `json:"files,omitempty"`
	UpdatedAt  time.Time             `json:"updated_at"`
}

type persistedDrafts struct {
	Version int                       `json:"version"`
	Drafts  map[string]persistedDraft `json:"drafts,omitempty"`
	Rescued []persistedDraft          `json:"rescued,omitempty"`
}

// draftStore isolates unsent drafts per conversation ("" for a new conversation)
// and persists them to drafts.json across app restarts.
type draftStore struct {
	path           string
	now            func() time.Time
	active         string
	bySession      map[string]savedDraft
	synced         map[string]persistedDraft
	syncedRescued  []persistedDraft
	initialRescued []unsent
	rescued        func() []unsent
	onRescuedSync  func([]persistedDraft)
	corrupt        bool
	loadProblem    string
	onError        func(string)
	lastErr        string
	hadFile        bool
}

func draftsPathOf(prefsPath string) string {
	if prefsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(prefsPath), draftsFile)
}

func newDraftStore(path string, now func() time.Time) *draftStore {
	if now == nil {
		now = time.Now
	}
	ds := &draftStore{path: path, now: now, bySession: map[string]savedDraft{}, synced: map[string]persistedDraft{}}
	if path == "" {
		return ds
	}
	saved, ok, err := readDraftsFile(path)
	if err != nil {
		// [FAILURE-CLASS] Unreadable, corrupt, or newer drafts.json falls back to memory without overwriting it.
		ds.corrupt = true
		ds.loadProblem = problemOf("Unsent drafts could not be read; keeping drafts in memory without changing the file", err)
		return ds
	}
	if !ok {
		return ds
	}
	ds.hadFile = true
	ds.hydratePersisted(saved)
	return ds
}

func (ds *draftStore) hydratePersisted(saved persistedDrafts) {
	for id, pd := range saved.Drafts {
		if entry := fromPersistedDraft(pd); !entry.empty() {
			ds.bySession[id] = entry
			ds.synced[id] = pd
		}
	}
	for _, pd := range saved.Rescued {
		if pd.PendingPID > 0 && processAlive(pd.PendingPID) {
			continue
		}
		pd.PendingPID = 0
		if m, ok := unsentFromPersisted(pd); ok {
			ds.initialRescued = append(ds.initialRescued, m)
			ds.syncedRescued = append(ds.syncedRescued, pd)
		}
	}
}

func unsentFromPersisted(pd persistedDraft) (unsent, bool) {
	var files []contract.Attachment
	for _, f := range pd.Files {
		if f.Valid() {
			files = append(files, f)
		}
	}
	if strings.TrimSpace(pd.Text) == "" && len(files) == 0 {
		return unsent{}, false
	}
	return unsent{
		text:     pd.Text,
		files:    files,
		why:      cmp.Or(pd.Why, deletedDraftWhy),
		persist:  true,
		rescueID: pd.ID,
		updated:  pd.UpdatedAt,
	}, true
}

func fromPersistedDraft(pd persistedDraft) savedDraft {
	files := map[string]handed{}
	for _, f := range pd.Files {
		if !f.Valid() {
			continue
		}
		files[f.Label] = handed{Attachment: f, key: keyOf(f)}
	}
	text := written(pd.Text, files)
	if len(files) == 0 {
		files = nil
	}
	return savedDraft{text: text, files: files, updated: pd.UpdatedAt}
}

// loadInitial restores any persisted draft for a new conversation on startup.
func (ds *draftStore) loadInitial(d *draft, h *handing) {
	if entry, ok := ds.bySession[""]; ok {
		ds.apply(entry, d, h)
	}
}

func (ds *draftStore) snapshot(d *draft, h *handing) savedDraft {
	text := d.Peek()
	back := d.back.Peek()
	known := h.files.Peek()
	kept := map[string]handed{}
	for _, f := range namedIn(text+"\n"+back.kept, known) {
		kept[f.Label] = f
	}
	if len(kept) == 0 {
		kept = nil
	}
	prev := ds.bySession[ds.active]
	updated := prev.updated
	if updated.IsZero() || prev.text != text || prev.back != back || !sameHandedMap(prev.files, kept) {
		updated = ds.now()
	}
	return savedDraft{text: text, files: kept, back: back, regained: h.regained, updated: updated}
}

func sameHandedMap(a, b map[string]handed) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || va.key != vb.key || va.Path != vb.Path || va.Label != vb.Label || len(va.Data) != len(vb.Data) {
			return false
		}
	}
	return true
}

func (ds *draftStore) apply(entry savedDraft, d *draft, h *handing) {
	files := maps.Clone(entry.files)
	if files == nil {
		files = map[string]handed{}
	}
	h.files.Set(files)
	h.regained = entry.regained
	d.load(entry.text, entry.back)
}

func (ds *draftStore) recordActive(d *draft, h *handing) {
	cur := ds.snapshot(d, h)
	if cur.empty() {
		delete(ds.bySession, ds.active)
		return
	}
	ds.bySession[ds.active] = cur
}

// switchTo saves the active conversation's draft and loads nextID's draft.
func (ds *draftStore) switchTo(nextID string, d *draft, h *handing) {
	if nextID == ds.active {
		return
	}
	d.stayHere()
	ds.recordActive(d, h)
	ds.active = nextID
	ds.apply(ds.bySession[nextID], d, h)
	ds.flush(d, h)
}

// promote reassigns the active composer draft from the current key to nextID
// without clearing or swapping the composer (e.g. when a new Session is created).
func (ds *draftStore) promote(nextID string, d *draft, h *handing) {
	if nextID == ds.active {
		return
	}
	delete(ds.bySession, ds.active)
	ds.active = nextID
	ds.flush(d, h)
}

// promoteReset reassigns the active composer draft to nextID and resets editor
// undo history so Cmd+Z in a newly forked conversation cannot recover discarded
// source-conversation text.
func (ds *draftStore) promoteReset(nextID string, d *draft, h *handing) {
	if nextID == ds.active {
		return
	}
	cur := ds.snapshot(d, h)
	cur.back = goingBack{}
	delete(ds.bySession, ds.active)
	ds.active = nextID
	ds.apply(cur, d, h)
	ds.flush(d, h)
}

// putStored saves a previously captured non-active draft under id and flushes.
func (ds *draftStore) putStored(id string, entry savedDraft, d *draft, h *handing) {
	if id == "" || id == ds.active || entry.empty() {
		return
	}
	ds.bySession[id] = entry
	ds.flush(d, h)
}

// moveStored moves a saved non-active draft from one conversation key to
// another (e.g. a follow-up typed in a new conversation before switching away
// while its Session was still being created).
func (ds *draftStore) moveStored(from, to string, d *draft, h *handing) {
	if from == to || from == ds.active || to == ds.active {
		return
	}
	entry, ok := ds.bySession[from]
	if !ok || entry.empty() {
		return
	}
	delete(ds.bySession, from)
	ds.bySession[to] = entry
	ds.flush(d, h)
}

// promotePreserve moves the active composer draft onto nextID while keeping any
// existing draft at nextID underneath it (used when another Client deletes the
// open conversation).
func (ds *draftStore) promotePreserve(nextID string, d *draft, h *handing) {
	cur := ds.snapshot(d, h)
	cur.back = goingBack{}
	delete(ds.bySession, ds.active)
	ds.active = nextID
	hasCur := strings.TrimSpace(cur.text) != ""
	existing := ds.bySession[nextID]
	hasExisting := strings.TrimSpace(existing.text) != ""
	switch {
	case hasCur && hasExisting:
		merged := maps.Clone(existing.files)
		if merged == nil {
			merged = map[string]handed{}
		}
		h.files.Set(merged)
		h.regained = existing.regained
		adopted := h.adopt(said(cur.text), attachments(namedIn(cur.text, cur.files)))
		d.load(over(adopted, existing.text), goingBack{})
	case !hasCur:
		ds.apply(existing, d, h)
	default:
		d.back.Set(goingBack{})
	}
	ds.flush(d, h)
}

// storedIDs returns sorted non-empty session IDs with saved drafts.
func (ds *draftStore) storedIDs() []string {
	ids := make([]string, 0, len(ds.bySession))
	for id, entry := range ds.bySession {
		if id != "" && !entry.empty() {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// take removes and returns a non-active conversation's saved draft without
// flushing; callers that transfer it into rescued state flush once afterwards.
func (ds *draftStore) take(id string) (savedDraft, bool) {
	entry, ok := ds.bySession[id]
	if !ok || entry.empty() {
		delete(ds.bySession, id)
		return savedDraft{}, false
	}
	delete(ds.bySession, id)
	return entry, true
}

// drop discards the saved draft for id (and clears the composer if id is active).
func (ds *draftStore) drop(id string, d *draft, h *handing) {
	delete(ds.bySession, id)
	if id == ds.active {
		ds.apply(savedDraft{}, d, h)
	}
	ds.flush(d, h)
}

// watch debounces disk persistence as the person types or changes attachments.
func (ds *draftStore) watch(d *draft, h *handing) {
	if ds.path == "" || ds.corrupt {
		return
	}
	clock := ui.Current()
	var stop func()
	ui.OnCleanup(func() {
		if stop != nil {
			stop()
		}
	})
	schedule := func() {
		if stop != nil {
			stop()
		}
		stop = clock.After(draftSaveDelay, func() { ds.flush(d, h) })
	}
	ui.Watch(d.Get, func(now, prev string) {
		if now != prev {
			schedule()
		}
	})
	ui.WatchFunc(h.files.Get, func(now, prev map[string]handed) {
		if !sameHandedMap(now, prev) {
			schedule()
		}
	}, nil)
}

// flush merges local draft changes atomically under a file lock when modified.
func (ds *draftStore) flush(d *draft, h *handing) {
	ds.recordActive(d, h)
	if ds.path == "" || ds.corrupt {
		return
	}
	local := ds.encodePersisted()
	if len(local.Drafts) == 0 && len(local.Rescued) == 0 && !ds.hadFile {
		return
	}
	delta := computeDraftDelta(local, ds.synced, ds.syncedRescued)
	if delta.empty() {
		return
	}
	promoted, err := updateDraftsFile(ds.path, delta)
	if err != nil {
		ds.reportSaveError(err)
		return
	}
	ds.applyFlushResult(local, promoted)
}

func (ds *draftStore) reportSaveError(err error) {
	msg := problemOf("Unsent drafts could not be saved", err)
	if ds.onError != nil && msg != ds.lastErr {
		ds.lastErr = msg
		ds.onError(msg)
	}
}

func (ds *draftStore) applyFlushResult(local persistedDrafts, promoted []persistedDraft) {
	ds.lastErr = ""
	ds.hadFile = true
	ds.synced = local.Drafts
	if ds.synced == nil {
		ds.synced = map[string]persistedDraft{}
	}
	ds.syncedRescued = mergeSyncedRescued(local.Rescued, promoted)
	if len(promoted) > 0 && ds.onRescuedSync != nil {
		ds.onRescuedSync(promoted)
	}
}

// mergeSyncedRescued keeps the local synchronization baseline intact (so
// rescues dismissed by another build are never re-added) while updating only
// IDs explicitly promoted during this flush.
func mergeSyncedRescued(local, promoted []persistedDraft) []persistedDraft {
	if len(promoted) == 0 {
		return local
	}
	ids := rescuedIDSet(promoted)
	out := make([]persistedDraft, 0, len(local)+len(promoted))
	for _, item := range local {
		if !ids[item.ID] {
			out = append(out, item)
		}
	}
	return append(out, promoted...)
}
