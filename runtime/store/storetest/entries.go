package storetest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// at is the moment a number of seconds after the one the suite's times start at.
func at(second int) time.Time {
	return time.Date(2026, 10, 17, 0, 0, second, 0, time.UTC)
}

// entry builds an Entry whose Data names its position and its writer, so a check
// can tell which writer's Entry a store kept.
func entry(seq uint64, kind core.EventKind, layer record.Layer, writer string) record.Entry {
	e := filled[record.Entry](seq)
	e.Seq, e.Kind, e.Layer = seq, kind, layer
	e.Data = fmt.Appendf(nil, `{"seq":%d,"writer":%q}`, seq, writer)
	return e
}

// checkpoint is the first Entry of a Record: a session_created Event.
func checkpoint(writer string) record.Entry {
	return entry(1, core.EventKindSessionCreated, record.LayerFact, writer)
}

// compaction is a later Checkpoint: a compaction_ended Event.
func compaction(seq uint64, writer string) record.Entry {
	return entry(seq, core.EventKindCompactionEnded, record.LayerFact, writer)
}

func fact(seq uint64, writer string) record.Entry {
	return entry(seq, core.EventKindMessageCommitted, record.LayerFact, writer)
}

func logEntry(seq uint64, writer string) record.Entry {
	return entry(seq, core.EventKindTurnStarted, record.LayerLog, writer)
}

func segment(seq uint64, writer string) record.Entry {
	return entry(seq, core.EventKindSegmentClosed, record.LayerFact, writer)
}

// header is the Header of a write that leaves Record id at seq, by the writer of
// the epoch "epoch-"+id. Its Info names the position in Messages.
func header(id string, seq uint64) record.Header { return headerAt(id, seq, int(seq)) }

// headerAt is header with the second its Info was updated at.
func headerAt(id string, seq uint64, second int) record.Header {
	h := filled[record.Header](seq)
	h.Epoch, h.Info.ID, h.Info.Messages, h.Info.UpdatedAt = "epoch-"+id, id, int(seq), at(second)
	return h
}

func seqs(entries []record.Entry) []uint64 {
	out := make([]uint64, len(entries))
	for i, e := range entries {
		out[i] = e.Seq
	}
	return out
}

// create writes a Record with a checkpoint, a fact and a log Entry.
func create(ctx context.Context, st store.Records, id string) ([]record.Entry, error) {
	entries := []record.Entry{checkpoint("a"), fact(2, "a"), logEntry(3, "a")}
	return entries, st.Create(ctx, id, entries, header(id, 3))
}

// createAndAppend writes Record "r1" with create, then appends a fact and a log
// Entry to it, and returns what each write held.
func createAndAppend(ctx context.Context, st store.Records) (entries, more []record.Entry, err error) {
	if entries, err = create(ctx, st, "r1"); err != nil {
		return nil, nil, fmt.Errorf("create: %w", err)
	}
	more = []record.Entry{fact(4, "a"), logEntry(5, "a")}
	if err := st.Append(ctx, "r1", 3, more, header("r1", 5)); err != nil {
		return nil, nil, fmt.Errorf("append: %w", err)
	}
	return entries, more, nil
}

// listerOf returns the handle as a Lister, or says what the Lister suite needs.
func listerOf(open Open) (store.Records, store.Lister, error) {
	handle := open()
	lister, ok := handle.(store.Lister)
	if !ok {
		return nil, nil, errors.New("the Records the backing opens is not a store.Lister: RunLister checks a store that lists")
	}
	return handle, lister, nil
}

// listAll follows the Next of every page, at limit a page, and returns the
// Infos in the order they came. A page with no Infos and a Next, or a
// walk that does not end, is an error.
func listAll(ctx context.Context, lister store.Lister, limit int) ([]record.Info, error) {
	var all []record.Info
	cursor := ""
	for range 1000 {
		page, err := lister.List(ctx, store.ListQuery{Limit: limit, Cursor: cursor})
		if err != nil {
			return nil, fmt.Errorf("list with limit %d and cursor %q: %w", limit, cursor, err)
		}
		if limit > 0 && len(page.Infos) > limit {
			return nil, failf("List with limit %d returned a page of %d Infos: a page holds at most Limit", limit, len(page.Infos))
		}
		all = append(all, page.Infos...)
		if page.Next == "" {
			return all, nil
		}
		if len(page.Infos) == 0 {
			return nil, failf("List with limit %d returned an empty page that names a Next: a page without Infos is the last", limit)
		}
		cursor = page.Next
	}
	return nil, failf("List with limit %d did not reach the last page in 1000 pages: Next must be empty after the last page", limit)
}

func idsOf(infos []record.Info) []string {
	out := make([]string, len(infos))
	for i, info := range infos {
		out[i] = info.ID
	}
	return out
}
