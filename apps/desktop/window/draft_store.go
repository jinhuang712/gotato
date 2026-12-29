package window

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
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
	Text      string                `json:"text"`
	Files     []contract.Attachment `json:"files,omitempty"`
	UpdatedAt time.Time             `json:"updated_at"`
}

type persistedDrafts struct {
	Version int                       `json:"version"`
	Drafts  map[string]persistedDraft `json:"drafts,omitempty"`
}

// draftStore isolates unsent drafts per conversation ("" for a new conversation)
// and persists them to drafts.json across app restarts.
type draftStore struct {
	path        string
	now         func() time.Time
	active      string
	bySession   map[string]savedDraft
	corrupt     bool
	loadProblem string
	onError     func(string)
	lastErr     string
	hadFile     bool
	lastWritten []byte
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
	ds := &draftStore{path: path, now: now, bySession: map[string]savedDraft{}}
	if path == "" {
		return ds
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ds
	}
	if err != nil {
		// [FAILURE-CLASS] Unreadable drafts file falls back to memory without overwriting it.
		ds.corrupt = true
		ds.loadProblem = problemOf("Unsent drafts could not be read; keeping drafts in memory without changing the file", err)
		return ds
	}
	var saved persistedDrafts
	if err := json.Unmarshal(data, &saved); err != nil {
		// [FAILURE-CLASS] Corrupt drafts.json falls back to memory without overwriting it.
		ds.corrupt = true
		ds.loadProblem = problemOf("Unsent drafts could not be read; keeping drafts in memory without changing the file", err)
		return ds
	}
	if saved.Version != 0 && saved.Version != draftsVersion {
		// [FAILURE-CLASS] Newer drafts.json schema falls back to memory without overwriting it.
		ds.corrupt = true
		ds.loadProblem = problemOf("Unsent drafts could not be read; keeping drafts in memory without changing the file", fmt.Errorf("unsupported version %d", saved.Version))
		return ds
	}
	ds.hadFile = true
	ds.lastWritten = data
	for id, pd := range saved.Drafts {
		if entry := fromPersistedDraft(pd); !entry.empty() {
			ds.bySession[id] = entry
		}
	}
	return ds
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

// take removes and returns a non-active conversation's saved draft, flushing
// the updated drafts file so deleted conversations do not leave orphan keys.
func (ds *draftStore) take(id string, d *draft, h *handing) (savedDraft, bool) {
	entry, ok := ds.bySession[id]
	if !ok || entry.empty() {
		delete(ds.bySession, id)
		return savedDraft{}, false
	}
	delete(ds.bySession, id)
	ds.flush(d, h)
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

// flush persists all non-empty drafts atomically when changes occurred.
func (ds *draftStore) flush(d *draft, h *handing) {
	ds.recordActive(d, h)
	if ds.path == "" || ds.corrupt {
		return
	}
	payload := ds.encodePersisted()
	if len(payload.Drafts) == 0 && !ds.hadFile {
		return
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	if bytes.Equal(data, ds.lastWritten) {
		return
	}
	if err := writeDraftsFile(ds.path, data); err != nil {
		msg := problemOf("Unsent drafts could not be saved", err)
		if ds.onError != nil && msg != ds.lastErr {
			ds.lastErr = msg
			ds.onError(msg)
		}
		return
	}
	ds.lastErr = ""
	ds.hadFile = true
	ds.lastWritten = data
}

type keyedDraft struct {
	id    string
	entry savedDraft
}

func (ds *draftStore) recentDrafts() []keyedDraft {
	list := make([]keyedDraft, 0, len(ds.bySession))
	for id, entry := range ds.bySession {
		if !entry.empty() {
			list = append(list, keyedDraft{id: id, entry: entry})
		}
	}
	slices.SortFunc(list, func(a, b keyedDraft) int {
		if c := b.entry.updated.Compare(a.entry.updated); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
	if len(list) > maxSavedDrafts {
		list = list[:maxSavedDrafts]
	}
	return list
}

func (ds *draftStore) encodePersisted() persistedDrafts {
	out := persistedDrafts{Version: draftsVersion}
	imgBudget := maxPersistedTotalBytes
	for _, item := range ds.recentDrafts() {
		if pd, ok := toPersistedDraft(item.entry, &imgBudget); ok {
			if out.Drafts == nil {
				out.Drafts = map[string]persistedDraft{}
			}
			out.Drafts[item.id] = pd
		}
	}
	return out
}

func toPersistedDraft(s savedDraft, imgBudget *int) (persistedDraft, bool) {
	raw := s.text
	if s.back.edits {
		raw = s.back.kept
	}
	if strings.TrimSpace(raw) == "" {
		return persistedDraft{}, false
	}
	var kept []contract.Attachment
	dropped := map[string]bool{}
	for _, f := range namedIn(raw, s.files) {
		switch {
		case f.Path != "":
			kept = append(kept, contract.Attachment{Label: f.Label, Path: f.Path})
		case len(f.Data) > 0 && len(f.Data) <= maxPersistedImageBytes && *imgBudget >= len(f.Data):
			*imgBudget -= len(f.Data)
			kept = append(kept, contract.Attachment{Label: f.Label, Data: slices.Clone(f.Data)})
		default:
			dropped[f.Label] = true
		}
	}
	text := said(raw)
	for label := range dropped {
		text = strings.ReplaceAll(text, (contract.Attachment{Label: label}).Mark(), "")
	}
	if strings.TrimSpace(text) == "" && len(kept) == 0 {
		return persistedDraft{}, false
	}
	return persistedDraft{Text: text, Files: kept, UpdatedAt: s.updated}, true
}

func writeDraftsFile(path string, data []byte) error {
	path, err := prefsTarget(path)
	if err != nil {
		return fmt.Errorf("find drafts file: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, prefsDirMode); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_ = tmp.Chmod(draftsFileMode)
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	// [DATA-LOSS] A failed write leaves the old drafts file whole and no temporary file behind.
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}
