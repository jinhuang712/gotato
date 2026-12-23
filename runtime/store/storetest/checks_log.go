package storetest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

func checkCreateLoad(ctx context.Context, open Open) error {
	entries, err := create(ctx, open(), "r1")
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	loaded, err := open().Load(ctx, "r1")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}
	want := record.Loaded{Entries: entries[:2], Seq: 3, Header: header("r1", 3)}
	if err := sameLoad("Load after Create", loaded, want, ruleLoadFacts); err != nil {
		return err
	}
	all, err := open().Log(ctx, "r1", 0, 0)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	return sameEntries("Log after Create", all, entries, ruleLog)
}

func checkCreateTwice(ctx context.Context, open Open) error {
	if _, err := create(ctx, open(), "r1"); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if _, err := create(ctx, open(), "r1"); !errors.Is(err, store.ErrExists) {
		return failf("a second Create of the same ID returned %v, want ErrExists: Create must not overwrite a Record", err)
	}
	return nil
}

func checkAppend(ctx context.Context, open Open) error {
	entries, more, err := createAndAppend(ctx, open())
	if err != nil {
		return err
	}
	all := slices.Concat(entries, more)
	got, err := open().Log(ctx, "r1", 0, 0)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	if err := sameEntries("Log after Append", got, all, ruleLog); err != nil {
		return err
	}
	tail, err := open().Log(ctx, "r1", 3, 0)
	if err != nil {
		return fmt.Errorf("log after 3: %w", err)
	}
	if err := sameEntries("Log after 3", tail, more, "Log(after) must return the Entries with Seq above after, and every kind of them"); err != nil {
		return err
	}
	loaded, err := open().Load(ctx, "r1")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}
	want := record.Loaded{Entries: []record.Entry{all[0], all[1], all[3]}, Seq: 5, Header: header("r1", 5)}
	return sameLoad("Load after Append", loaded, want, ruleLoadFacts)
}

// checkLastCheckpoint checks that a load starts at the last Checkpoint, for each
// kind of one that comes after the first Entry.
func checkLastCheckpoint(ctx context.Context, open Open) error {
	for _, kind := range []core.EventKind{core.EventKindCompactionEnded, core.EventKindSessionRewound} {
		st, id := open(), string(kind)
		if _, err := create(ctx, st, id); err != nil {
			return fmt.Errorf("create: %w", err)
		}
		more := []record.Entry{entry(4, kind, record.LayerFact, "a"), logEntry(5, "a"), fact(6, "a")}
		if err := st.Append(ctx, id, 3, more, header(id, 6)); err != nil {
			return fmt.Errorf("append: %w", err)
		}
		loaded, err := open().Load(ctx, id)
		if err != nil {
			return fmt.Errorf("load: %w", err)
		}
		want := record.Loaded{Entries: []record.Entry{more[0], more[2]}, Seq: 6, Header: header(id, 6)}
		if err := sameLoad(fmt.Sprintf("Load after a %s Entry", kind), loaded, want, ruleCheckpoint); err != nil {
			return err
		}
	}
	return nil
}

// checkSpilledEntry checks the Entry of a spilled Tool Result, a log Entry of a
// megabyte. A store keeps it whole, Log(after seq-1) returns it first, and a load
// reads facts only, so it never reads the body.
func checkSpilledEntry(ctx context.Context, open Open) error {
	st := open()
	entries, err := create(ctx, st, "r1")
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	spilled := entry(4, core.EventKindToolResultSpilled, record.LayerLog, strings.Repeat("row,paid,41.20 ", 70000))
	more := []record.Entry{spilled, fact(5, "a")}
	if err := st.Append(ctx, "r1", 3, more, header("r1", 5)); err != nil {
		return fmt.Errorf("append: %w", err)
	}
	got, err := open().Log(ctx, "r1", 3, 0)
	if err != nil {
		return fmt.Errorf("log after 3: %w", err)
	}
	if err := sameEntries("Log after 3 over a megabyte Entry", got, more, "a log Entry of a megabyte must be kept whole and returned by Log at its position"); err != nil {
		return err
	}
	loaded, err := open().Load(ctx, "r1")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}
	want := record.Loaded{Entries: append(entries[:2:2], more[1]), Seq: 5, Header: header("r1", 5)}
	return sameLoad("Load over a megabyte log Entry", loaded, want, ruleLoadFacts+", so a load never reads a spilled body")
}

// checkSegments checks that a load hands back the segment_closed Entries from
// before the last Checkpoint apart from the facts, since the Checkpoint lists
// the Segments it uses by number and does not hold their Messages, and that a
// segment_closed Entry after the Checkpoint is an ordinary fact.
func checkSegments(ctx context.Context, open Open) error {
	st := open()
	first := []record.Entry{checkpoint("a"), segment(2, "a"), fact(3, "a"), logEntry(4, "a")}
	if err := st.Create(ctx, "r1", first, header("r1", 4)); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	loaded, err := open().Load(ctx, "r1")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}
	want := record.Loaded{Entries: first[:3], Seq: 4, Header: header("r1", 4)}
	if err := sameLoad("Load from the first Checkpoint", loaded, want, ruleSegments); err != nil {
		return err
	}
	more := []record.Entry{segment(5, "a"), compaction(6, "a"), segment(7, "a"), fact(8, "a")}
	if err := st.Append(ctx, "r1", 4, more, header("r1", 8)); err != nil {
		return fmt.Errorf("append: %w", err)
	}
	loaded, err = open().Load(ctx, "r1")
	if err != nil {
		return fmt.Errorf("load after a compaction: %w", err)
	}
	want = record.Loaded{Segments: []record.Entry{first[1], more[0]}, Entries: more[1:], Seq: 8, Header: header("r1", 8)}
	return sameLoad("Load after a compaction", loaded, want, ruleSegments)
}

// checkLoadRacingAppends holds a store to the one read of a Load. A writer
// appends one fact at a time, and each write's Header names the position it
// leaves the Record at (Info.Messages); readers Load all the while. A Load whose
// Entries come from one write and whose Header, or position, comes from another,
// as one that reads in two steps does, fails.
func checkLoadRacingAppends(ctx context.Context, open Open) error {
	const writes, readers = 120, 3
	st := open()
	if err := st.Create(ctx, "r1", []record.Entry{checkpoint("w")}, header("r1", 1)); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	done := make(chan struct{})
	return errors.Join(atOnce(readers+1, func(i int) error {
		if i < readers {
			return readLoads(ctx, open(), done)
		}
		defer close(done)
		for seq := uint64(2); seq <= writes; seq++ {
			if err := st.Append(ctx, "r1", seq-1, []record.Entry{fact(seq, "w")}, header("r1", seq)); err != nil {
				return fmt.Errorf("append: %w", err)
			}
			time.Sleep(50 * time.Microsecond)
		}
		return nil
	})...)
}

// readLoads Loads "r1" until done is closed, and returns the first Load that is
// not one write's.
func readLoads(ctx context.Context, reader store.Records, done <-chan struct{}) error {
	for {
		select {
		case <-done:
			return nil
		default:
		}
		loaded, err := reader.Load(ctx, "r1")
		if err != nil {
			return fmt.Errorf("load: %w", err)
		}
		if len(loaded.Entries) == 0 {
			return failf("a Load returned no Entries: %s", ruleOneRead)
		}
		last := loaded.Entries[len(loaded.Entries)-1].Seq
		if last != loaded.Seq || uint64(loaded.Header.Info.Messages) != loaded.Seq {
			return failf("a Load returned Seq %d, a last Entry at %d, and a Header written at %d (Info.Messages): %s",
				loaded.Seq, last, loaded.Header.Info.Messages, ruleOneRead)
		}
	}
}

// checkLogLimit holds a store to Log's limit: at most limit Entries, from the
// first after the position, and every Entry when limit is 0.
func checkLogLimit(ctx context.Context, open Open) error {
	entries, more, err := createAndAppend(ctx, open())
	if err != nil {
		return err
	}
	all := slices.Concat(entries, more)
	for _, c := range []struct {
		after uint64
		limit int
		want  []record.Entry
	}{
		{0, 1, all[:1]},
		{0, 4, all[:4]},
		{2, 2, all[2:4]},
		{3, 1, all[3:4]},
		{4, 10, all[4:]},
		{5, 1, nil},
		{0, 0, all},
		{0, -1, all},
	} {
		got, err := open().Log(ctx, "r1", c.after, c.limit)
		if err != nil {
			return fmt.Errorf("log after %d, limit %d: %w", c.after, c.limit, err)
		}
		if err := sameEntries(fmt.Sprintf("Log after %d, limit %d", c.after, c.limit), got, c.want, ruleLogLimit); err != nil {
			return err
		}
	}
	return nil
}

// checkLogPastHead checks that Log after the head, or far past it, is an
// empty answer and not an error.
func checkLogPastHead(ctx context.Context, open Open) error {
	if _, err := create(ctx, open(), "r1"); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	for _, after := range []uint64{3, 4, 1000} {
		got, err := open().Log(ctx, "r1", after, 0)
		if err != nil || len(got) != 0 {
			return failf("Log after %d of a Record whose head is 3 returned %d Entries, %v, want none and no error", after, len(got), err)
		}
	}
	return nil
}
