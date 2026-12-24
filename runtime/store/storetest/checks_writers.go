package storetest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

func checkStaleWriter(ctx context.Context, open Open) error {
	if _, err := create(ctx, open(), "r1"); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	first, second := open(), open()
	winner := []record.Entry{fact(4, "first")}
	if err := first.Append(ctx, "r1", 3, winner, header("r1", 4)); err != nil {
		return fmt.Errorf("first append: %w", err)
	}
	stale := []record.Entry{fact(4, "second"), fact(5, "second")}
	if err := second.Append(ctx, "r1", 3, stale, header("r1", 5)); !errors.Is(err, store.ErrConflict) {
		return failf("an Append for a position another writer already wrote returned %v, want ErrConflict: a position is written once", err)
	}
	got, err := open().Log(ctx, "r1", 3, 0)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	return sameEntries("Log after the refused Append", got, winner, ruleAtomic)
}

func checkContinuesHead(ctx context.Context, open Open) error {
	st := open()
	if _, err := create(ctx, st, "r1"); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if err := st.Append(ctx, "r1", 4, []record.Entry{fact(5, "a")}, header("r1", 5)); !errors.Is(err, store.ErrConflict) {
		return failf("an Append with after 4 to a Record whose head is 3 returned %v, want ErrConflict: a write must start at the head", err)
	}
	if err := st.Append(ctx, "r1", 3, []record.Entry{fact(5, "a")}, header("r1", 5)); !models.IsCode(err, models.CodeInvalidArgument) {
		return failf("an Append whose first Entry has Seq 5 after 3 returned %v, want invalid_argument: "+
			"a write's Entries must have the Seqs after+1, after+2 and so on (call store.CheckBatch first)", err)
	}
	loaded, err := open().Load(ctx, "r1")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}
	if loaded.Seq != 3 {
		return failf("a refused Append moved the position to %d, want 3: %s", loaded.Seq, ruleAtomic)
	}
	return nil
}

// checkBadBatch checks that a store refuses a write that says nothing, and a
// Record that a Load could not start at, and that it keeps nothing of either.
func checkBadBatch(ctx context.Context, open Open) error {
	st := open()
	for _, batch := range []struct {
		what    string
		entries []record.Entry
	}{{"no Entries", nil}, {"a first Entry that is no Checkpoint", []record.Entry{fact(1, "a")}}} {
		if err := st.Create(ctx, "r1", batch.entries, header("r1", 1)); !models.IsCode(err, models.CodeInvalidArgument) {
			return failf("Create with %s returned %v, want invalid_argument (call store.CheckBatch first)", batch.what, err)
		}
		if _, err := open().Load(ctx, "r1"); !errors.Is(err, record.ErrNotFound) {
			return failf("Load after a Create with %s was refused returned %v, want ErrNotFound: %s", batch.what, err, ruleAtomic)
		}
	}
	first, err := create(ctx, st, "r1")
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if err := st.Append(ctx, "r1", 3, nil, header("r1", 3)); !models.IsCode(err, models.CodeInvalidArgument) {
		return failf("an Append with no Entries returned %v, want invalid_argument (call store.CheckBatch first)", err)
	}
	log, err := open().Log(ctx, "r1", 0, 0)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	return sameEntries("Log after the refused Append", log, first, ruleAtomic)
}

// racers is how many Instances race for one thing.
const racers = 8

// raceForOne runs try at once for each racer and returns the one that succeeded.
// Exactly one must, and every other must get lost.
func raceForOne(prize string, lost error, try func(racer int) error) (winner int, err error) {
	winner = -1
	for i, err := range atOnce(racers, try) {
		switch {
		case err == nil && winner >= 0:
			return 0, failf("Instances %d and %d both won %s: one of them must get %v", winner, i, prize, lost)
		case err == nil:
			winner = i
		case !errors.Is(err, lost):
			return 0, failf("Instance %d, which lost the race for %s, got %v, want %v", i, prize, err, lost)
		}
	}
	if winner < 0 {
		return 0, failf("no Instance won %s: one of them must", prize)
	}
	return winner, nil
}

func checkRace(ctx context.Context, open Open) error {
	if _, err := create(ctx, open(), "r1"); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	batch := func(racer int) []record.Entry {
		writer := fmt.Sprintf("writer-%d", racer)
		return []record.Entry{fact(4, writer), fact(5, writer)}
	}
	winner, err := raceForOne("position 4", store.ErrConflict, func(racer int) error {
		return open().Append(ctx, "r1", 3, batch(racer), header("r1", 5))
	})
	if err != nil {
		return err
	}
	got, err := open().Log(ctx, "r1", 3, 0)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	return sameEntries("Log after the race", got, batch(winner), "the Entries of the writer that won must all be stored, and none of the others: "+ruleAtomic)
}

// checkConcurrentCreate checks that of Instances creating one ID at once,
// exactly one wins and the others get ErrExists, and the winner's Record stays.
func checkConcurrentCreate(ctx context.Context, open Open) error {
	batch := func(racer int) ([]record.Entry, record.Header) {
		writer := fmt.Sprintf("creator-%d", racer)
		return []record.Entry{checkpoint(writer), fact(2, writer)}, withEpoch(header("r1", 2), "epoch-"+writer)
	}
	winner, err := raceForOne("the ID r1", store.ErrExists, func(racer int) error {
		entries, h := batch(racer)
		return open().Create(ctx, "r1", entries, h)
	})
	if err != nil {
		return err
	}
	loaded, err := open().Load(ctx, "r1")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}
	entries, h := batch(winner)
	return sameLoad("Load after the race", loaded, record.Loaded{Entries: entries, Seq: 2, Header: h}, ruleAtomic)
}

// checkEmptyEpoch holds a store to the first rule of its epoch: Create and
// Append refuse a Header that names none, with invalid_argument, and write
// nothing. With none, a writer of a deleted Record could not be told from the
// writer of the Record created again.
func checkEmptyEpoch(ctx context.Context, open Open) error {
	st := open()
	first := []record.Entry{checkpoint("a")}
	if err := st.Create(ctx, "r1", first, withEpoch(header("r1", 1), "")); !models.IsCode(err, models.CodeInvalidArgument) {
		return failf("Create with an empty Epoch returned %v, want invalid_argument: Header.Epoch is required", err)
	}
	if _, err := st.Load(ctx, "r1"); !errors.Is(err, record.ErrNotFound) {
		return failf("Load after a refused Create returned %v, want ErrNotFound: %s", err, ruleAtomic)
	}
	if err := st.Create(ctx, "r1", first, header("r1", 1)); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if err := st.Append(ctx, "r1", 1, []record.Entry{fact(2, "a")}, withEpoch(header("r1", 2), "")); !models.IsCode(err, models.CodeInvalidArgument) {
		return failf("Append with an empty Epoch returned %v, want invalid_argument: Header.Epoch is required", err)
	}
	log, err := st.Log(ctx, "r1", 0, 0)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	return sameEntries("Log after the refused Append", log, first, ruleAtomic)
}

// checkEpochKept: a store keeps Header.Epoch with the rest of the Header, from
// Create through Append, and returns it from Load. A store that drops it would
// give a Record one epoch in its Entries and another in its Header, and every
// stream resume would be refused.
func checkEpochKept(ctx context.Context, open Open) error {
	st := open()
	const epoch = "epoch-1"
	epochAfter := func(call string) error {
		loaded, err := open().Load(ctx, "epoch")
		if err != nil {
			return fmt.Errorf("load: %w", err)
		}
		if loaded.Header.Epoch != epoch {
			return failf("Load after %s returned Epoch %q, want %q: a store must keep Header.Epoch", call, loaded.Header.Epoch, epoch)
		}
		return nil
	}
	if err := st.Create(ctx, "epoch", []record.Entry{checkpoint("a")}, withEpoch(header("epoch", 1), epoch)); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if err := epochAfter("Create"); err != nil {
		return err
	}
	if err := st.Append(ctx, "epoch", 1, []record.Entry{fact(2, "a")}, withEpoch(header("epoch", 2), epoch)); err != nil {
		return fmt.Errorf("append: %w", err)
	}
	return epochAfter("Append")
}

// checkDeletedWriter holds a store to the epoch in Append's Header: a writer
// of a Record that was deleted and created again under the same ID gets
// ErrNotFound, whether or not the new Record is as long as the old one was,
// and the new Record is left as it was.
func checkDeletedWriter(ctx context.Context, open Open) error {
	old := open()
	if err := createWithEpoch(ctx, old, "a", "epoch-old"); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	// A write that lands warms any cache the handle keeps.
	if err := appendWithEpoch(ctx, old, "a", "epoch-old"); err != nil {
		return fmt.Errorf("append: %w", err)
	}
	if err := open().Delete(ctx, "r1"); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	if err := checkNewRecordSameLength(ctx, open, old); err != nil {
		return err
	}
	return checkNewRecordLonger(ctx, open, old)
}

// checkNewRecordSameLength creates Record "r1" again, as long as the one the
// writer old wrote, so that a check of the length passes, and checks that old's
// Append is ErrNotFound and writes nothing.
func checkNewRecordSameLength(ctx context.Context, open Open, old store.Records) error {
	fresh := open()
	if err := createWithEpoch(ctx, fresh, "b", "epoch-new"); err != nil {
		return fmt.Errorf("create again: %w", err)
	}
	if err := appendWithEpoch(ctx, fresh, "b", "epoch-new"); err != nil {
		return fmt.Errorf("append to the new record: %w", err)
	}
	err := old.Append(ctx, "r1", 4, []record.Entry{fact(5, "a")}, withEpoch(header("r1", 5), "epoch-old"))
	if !errors.Is(err, record.ErrNotFound) {
		return failf("an Append by the writer of the deleted Record, at the new Record's length, returned %v, want ErrNotFound: "+
			"Append must compare Header.Epoch before the position", err)
	}
	loaded, err := open().Load(ctx, "r1")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}
	want := record.Loaded{
		Entries: []record.Entry{checkpoint("b"), fact(2, "b"), fact(4, "b")},
		Seq:     4, Header: withEpoch(header("r1", 4), "epoch-new"),
	}
	return sameLoad("Load of the new Record after the refused Append", loaded, want, ruleAtomic)
}

// checkNewRecordLonger creates Record "r1" again, longer than the one the writer
// old wrote and in one batch that covers the position old wants, and checks that
// old's Append is ErrNotFound and writes nothing.
func checkNewRecordLonger(ctx context.Context, open Open, old store.Records) error {
	if err := open().Delete(ctx, "r1"); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	if err := createWithEpoch(ctx, old, "a", "epoch-third"); err != nil {
		return fmt.Errorf("create a third time: %w", err)
	}
	if err := open().Delete(ctx, "r1"); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	longer := []record.Entry{checkpoint("c"), fact(2, "c"), logEntry(3, "c"), fact(4, "c")}
	if err := open().Create(ctx, "r1", longer, withEpoch(header("r1", 4), "epoch-fourth")); err != nil {
		return fmt.Errorf("create a fourth time: %w", err)
	}
	if err := appendWithEpoch(ctx, old, "a", "epoch-third"); !errors.Is(err, record.ErrNotFound) {
		return failf("an Append by the writer of the deleted Record, over a position the new Record holds, returned %v, want ErrNotFound: "+
			"a mismatch of Header.Epoch is ErrNotFound, not ErrConflict, and it is checked before the position", err)
	}
	log, err := open().Log(ctx, "r1", 0, 0)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	return sameEntries("Log after the refused Append", log, longer, "the refused Append must not write any Entry into the new Record, and "+ruleLog)
}

// withEpoch returns h with its Epoch set.
func withEpoch(h record.Header, epoch string) record.Header {
	h.Epoch = epoch
	return h
}

// createWithEpoch creates Record "r1" as create does, written by writer and of
// the given epoch.
func createWithEpoch(ctx context.Context, st store.Records, writer, epoch string) error {
	entries := []record.Entry{checkpoint(writer), fact(2, writer), logEntry(3, writer)}
	return st.Create(ctx, "r1", entries, withEpoch(header("r1", 3), epoch))
}

// appendWithEpoch appends one fact of writer to Record "r1" after the head
// that create leaves, of the given epoch.
func appendWithEpoch(ctx context.Context, st store.Records, writer, epoch string) error {
	return st.Append(ctx, "r1", 3, []record.Entry{fact(4, writer)}, withEpoch(header("r1", 4), epoch))
}

// checkEpochBeforePosition checks that an Append of a writer of a deleted and
// re-created Record is ErrNotFound also when its position is wrong too.
//
// [OWNERSHIP] ErrConflict would tell that writer to load the new Record and go on in it.
func checkEpochBeforePosition(ctx context.Context, open Open) error {
	if _, err := create(ctx, open(), "r1"); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	err := open().Append(ctx, "r1", 8, []record.Entry{fact(9, "x")}, withEpoch(header("r1", 9), "epoch-other"))
	if !errors.Is(err, record.ErrNotFound) {
		return failf("an Append naming another epoch at a position that is not the head returned %v, want ErrNotFound", err)
	}
	return nil
}
