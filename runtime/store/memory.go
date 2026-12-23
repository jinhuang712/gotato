package store

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/runtime/record"
)

// MemoryStore keeps Records and Liveness rows in memory. It is the store for
// library use and tests; nothing about the runtime requires anything more
// durable. It is Records, Liveness and Lister, and a Store takes it for
// each: Store{Records: m, Liveness: m}.
type MemoryStore struct {
	mu        sync.Mutex
	records   map[string]*memoryRecord
	instances map[string]timedRow
	now       func() time.Time
}

type memoryRecord struct {
	entries []record.Entry
	header  record.Header
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore(options ...Option) *MemoryStore {
	config := newStoreConfig(options)
	return &MemoryStore{records: map[string]*memoryRecord{}, instances: map[string]timedRow{}, now: config.now}
}

// Create implements Records.
func (m *MemoryStore) Create(ctx context.Context, id string, entries []record.Entry, h record.Header) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := CheckID(id); err != nil {
		return err
	}
	if err := CheckBatch(0, entries, h); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.records[id]; ok {
		return ErrExists
	}
	m.records[id] = &memoryRecord{entries: cloneEntries(entries), header: cloneHeader(h)}
	return nil
}

// Append implements Records.
func (m *MemoryStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := CheckID(id); err != nil {
		return err
	}
	if err := CheckBatch(after, entries, h); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.records[id]
	// [OWNERSHIP] a Record of another epoch was created again under the ID, and is not the writer's.
	if !ok || rec.header.Epoch != h.Epoch {
		return record.ErrNotFound
	}
	if uint64(len(rec.entries)) != after {
		return ErrConflict
	}
	rec.entries = append(rec.entries, cloneEntries(entries)...)
	rec.header = cloneHeader(h)
	return nil
}

// Load implements Records.
func (m *MemoryStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	if err := ctx.Err(); err != nil {
		return record.Loaded{}, err
	}
	if err := CheckID(id); err != nil {
		return record.Loaded{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.records[id]
	if !ok {
		return record.Loaded{}, record.ErrNotFound
	}
	entries, segments := loadedFrom(rec.entries)
	return record.Loaded{Entries: cloneEntries(entries), Segments: cloneEntries(segments), Seq: uint64(len(rec.entries)), Header: cloneHeader(rec.header)}, nil
}

// Log implements Records.
func (m *MemoryStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := CheckID(id); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.records[id]
	if !ok {
		return nil, record.ErrNotFound
	}
	if after >= uint64(len(rec.entries)) {
		return nil, nil
	}
	rest := rec.entries[after:]
	if limit > 0 && len(rest) > limit {
		rest = rest[:limit]
	}
	return cloneEntries(rest), nil
}

// List implements Lister: a page of the Records, the most recently updated
// first, of defaultListLimit when the query names no Limit.
func (m *MemoryStore) List(ctx context.Context, q ListQuery) (ListPage, error) {
	if err := ctx.Err(); err != nil {
		return ListPage{}, err
	}
	m.mu.Lock()
	infos := make([]record.Info, 0, len(m.records))
	for _, rec := range m.records {
		infos = append(infos, cloneInfo(rec.header.Info))
	}
	m.mu.Unlock()
	return pageOf(infos, q)
}

// Delete implements Records.
func (m *MemoryStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := CheckID(id); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.records[id]; !ok {
		return record.ErrNotFound
	}
	delete(m.records, id)
	return nil
}

// Beat implements Liveness.
func (m *MemoryStore) Beat(ctx context.Context, row InstanceRow, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := CheckID(row.ID); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ttl <= 0 {
		delete(m.instances, row.ID)
		return nil
	}
	now := m.now()
	if current, ok := m.instances[row.ID]; ok && current.expired(now) {
		return ErrExpired
	}
	m.instances[row.ID] = timedRow{Row: row, Expires: now.Add(ttl)}
	return nil
}

// Instance implements Liveness.
func (m *MemoryStore) Instance(ctx context.Context, id string) (InstanceState, error) {
	if err := ctx.Err(); err != nil {
		return InstanceState{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// An unknown Instance has the zero row, which is expired.
	return m.instances[id].state(id, m.now()), nil
}

// cloneEntries copies entries, Data included, so a store and its caller never
// share bytes.
func cloneEntries(entries []record.Entry) []record.Entry {
	out := make([]record.Entry, len(entries))
	for i, entry := range entries {
		out[i] = entry
		out[i].Data = append([]byte(nil), entry.Data...)
	}
	return out
}

// cloneHeader copies h, so a store and its caller never share bytes.
func cloneHeader(h record.Header) record.Header {
	h.Info = cloneInfo(h.Info)
	return h
}

func cloneInfo(info record.Info) record.Info {
	info.Metadata = maps.Clone(info.Metadata)
	if info.LastRun != nil {
		last := *info.LastRun
		info.LastRun = &last
	}
	return info
}

var (
	_ Records  = (*MemoryStore)(nil)
	_ Lister   = (*MemoryStore)(nil)
	_ Liveness = (*MemoryStore)(nil)
)
