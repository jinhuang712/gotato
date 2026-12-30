package window

import (
	"bytes"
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
	notes    []lineNote
	files    map[string]handed
	back     goingBack
	regained string
	updated  time.Time
}

func (s savedDraft) empty() bool {
	return strings.TrimSpace(s.text) == "" && len(s.notes) == 0 && len(s.files) == 0 && s.back.key == "" && strings.TrimSpace(s.back.kept) == ""
}

// whole is the text of the draft with its comments as words, for what keeps or shows
// it away from its conversation.
func (s savedDraft) whole() string { return withNotesText(s.text, s.notes, wholePath) }

type persistedDraft struct {
	ID         string                `json:"id,omitempty"`
	Session    string                `json:"session,omitempty"`
	Why        string                `json:"why,omitempty"`
	PendingPID int                   `json:"pending_pid,omitempty"`
	Text       string                `json:"text"`
	Files      []contract.Attachment `json:"files,omitempty"`
	UpdatedAt  time.Time             `json:"updated_at"`
}

type persistedDrafts struct {
	Version   int                       `json:"version"`
	Drafts    map[string]persistedDraft `json:"drafts,omitempty"`
	Rescued   []persistedDraft          `json:"rescued,omitempty"`
	Dismissed map[string]time.Time      `json:"dismissed,omitempty"`
}

// draftStore isolates unsent drafts per conversation ("" for a new conversation)
// and persists them to drafts.json across app restarts via draftSync.
type draftStore struct {
	draftSync
	now       func() time.Time
	active    string
	bySession map[string]savedDraft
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
	ds := &draftStore{now: now, bySession: map[string]savedDraft{}}
	ds.path = path
	ds.synced = map[string]persistedDraft{}
	ds.load(ds.bySession)
	return ds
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
		session:  pd.Session,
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
	text, notes := d.Peek(), d.notes.Peek()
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
	if updated.IsZero() || prev.text != text || prev.back != back || !sameHandedMap(prev.files, kept) || !slices.Equal(prev.notes, notes) {
		updated = ds.now()
	}
	return savedDraft{text: text, notes: notes, files: kept, back: back, regained: h.regained, updated: updated}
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
	d.notes.Set(entry.notes)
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

// putStored saves a previously captured non-active draft under id and flushes,
// reporting whether id could accept the draft in the background.
func (ds *draftStore) putStored(id string, entry savedDraft, d *draft, h *handing) bool {
	if id == "" || id == ds.active || entry.empty() {
		return false
	}
	ds.bySession[id] = entry
	ds.flush(d, h)
	return true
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
	if ds.active != "" {
		ds.markDeletedSession(ds.active)
	}
	delete(ds.bySession, ds.active)
	ds.active = nextID
	hasCur := strings.TrimSpace(cur.text) != "" || len(cur.notes) > 0
	existing := ds.bySession[nextID]
	hasExisting := strings.TrimSpace(existing.text) != "" || len(existing.notes) > 0
	switch {
	case hasCur && hasExisting:
		merged := maps.Clone(existing.files)
		if merged == nil {
			merged = map[string]handed{}
		}
		h.files.Set(merged)
		h.regained = existing.regained
		adopted := h.adopt(said(cur.text), attachments(namedIn(cur.text, cur.files)))
		d.notes.Set(slices.Concat(cur.notes, existing.notes))
		d.load(over(adopted, existing.text), goingBack{})
	case !hasCur:
		ds.apply(existing, d, h)
	default:
		d.back.Set(goingBack{})
	}
	ds.flush(d, h)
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
	onChange(d.comments, slices.Equal, schedule)
	onChange(h.files.Get, sameHandedMap, schedule)
}

// onChange calls do each time what read returns is no longer the same.
func onChange[T any](read func() T, same func(a, b T) bool, do func()) {
	ui.WatchFunc(read, func(now, prev T) {
		if !same(now, prev) {
			do()
		}
	}, nil)
}

// flush records the active composer draft and merges changes onto drafts.json.
func (ds *draftStore) flush(d *draft, h *handing) {
	ds.recordActive(d, h)
	ds.sync(ds.bySession)
}

func samePersistedDraft(a, b persistedDraft) bool {
	if a.ID != b.ID || a.Session != b.Session || a.Why != b.Why || a.PendingPID != b.PendingPID || a.Text != b.Text || !a.UpdatedAt.Equal(b.UpdatedAt) || len(a.Files) != len(b.Files) {
		return false
	}
	for i := range a.Files {
		fa, fb := a.Files[i], b.Files[i]
		if fa.Label != fb.Label || fa.Path != fb.Path || !bytes.Equal(fa.Data, fb.Data) {
			return false
		}
	}
	return true
}

func diffPersistedSlice(have, against []persistedDraft) []persistedDraft {
	var out []persistedDraft
	used := make([]bool, len(against))
	for _, item := range have {
		matched := false
		for i, other := range against {
			if !used[i] && samePersistedDraft(item, other) {
				used[i] = true
				matched = true
				break
			}
		}
		if !matched {
			out = append(out, item)
		}
	}
	return out
}
