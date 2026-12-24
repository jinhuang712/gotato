package storetest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// checkFieldsKept is the plain check of what every other check leans on: a write
// comes back with all its fields, after Create and after Append. It runs first,
// so a store that maps the fields it knew to columns and drops a new one reads
// that here, before any other rule is said to be broken.
func checkFieldsKept(ctx context.Context, open Open) error {
	st := open()
	first, second := checkpoint("a"), fact(2, "a")
	for _, write := range []struct {
		what string
		make func() error
		want record.Loaded
	}{
		{
			"Load after Create",
			func() error { return st.Create(ctx, "fields", []record.Entry{first}, header("fields", 1)) },
			record.Loaded{Entries: []record.Entry{first}, Seq: 1, Header: header("fields", 1)},
		},
		{
			"Load after Append",
			func() error { return st.Append(ctx, "fields", 1, []record.Entry{second}, header("fields", 2)) },
			record.Loaded{Entries: []record.Entry{first, second}, Seq: 2, Header: header("fields", 2)},
		},
	} {
		if err := write.make(); err != nil {
			return fmt.Errorf("the write before the %s: %w", write.what, err)
		}
		loaded, err := open().Load(ctx, "fields")
		if err != nil {
			return fmt.Errorf("load: %w", err)
		}
		if err := sameLoad(write.what, loaded, write.want, ruleLoadFacts); err != nil {
			return err
		}
	}
	log, err := open().Log(ctx, "fields", 0, 0)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	return sameEntries("Log", log, []record.Entry{first, second}, ruleLog)
}

func checkDelete(ctx context.Context, open Open) error {
	st := open()
	if _, err := create(ctx, st, "r1"); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if err := open().Delete(ctx, "r1"); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	if _, err := st.Load(ctx, "r1"); !errors.Is(err, record.ErrNotFound) {
		return failf("Load after Delete returned %v, want ErrNotFound", err)
	}
	if _, err := st.Log(ctx, "r1", 0, 0); !errors.Is(err, record.ErrNotFound) {
		return failf("Log after Delete returned %v, want ErrNotFound: Delete must remove the whole Record", err)
	}
	if err := st.Append(ctx, "r1", 3, []record.Entry{fact(4, "a")}, header("r1", 4)); !errors.Is(err, record.ErrNotFound) {
		return failf("Append after Delete returned %v, want ErrNotFound", err)
	}
	if err := st.Delete(ctx, "r1"); !errors.Is(err, record.ErrNotFound) {
		return failf("a second Delete returned %v, want ErrNotFound: Delete of a missing Record is an error, not a no-op", err)
	}
	return nil
}

// badKeys are keys no store keeps, which store.CheckID and
// store.CheckDefinitionKey refuse: maxBytes is the longest key they accept. A
// store may refuse more, but not fewer.
func badKeys(maxBytes int) []string {
	return []string{
		"", "a/b", `a\b`, "..", "a..b", ".hidden", "a\x00b", "a\nb", "a\xffb", "\xff",
		strings.Repeat("x", maxBytes+1), strings.Repeat("A", maxBytes+1),
	}
}

// refusesKey reports whether err is how a store refuses a key: ErrInvalidID, with
// the code invalid_argument, and never ErrNotFound, so a Session fails the same
// way on every store.
func refusesKey(err error) bool {
	return errors.Is(err, store.ErrInvalidID) && models.IsCode(err, models.CodeInvalidArgument)
}

// checkInvalidID holds every call that takes an ID to one rule for an ID it
// cannot keep.
func checkInvalidID(ctx context.Context, open Open) error {
	st := open()
	for _, id := range badKeys(store.MaxIDBytes) {
		for _, call := range []struct {
			name string
			make func() error
		}{
			{"Create", func() error { return st.Create(ctx, id, []record.Entry{checkpoint("a")}, header(id, 1)) }},
			{"Append", func() error { return st.Append(ctx, id, 1, []record.Entry{fact(2, "a")}, header(id, 2)) }},
			{"Load", func() error { _, err := st.Load(ctx, id); return err }},
			{"Log", func() error { _, err := st.Log(ctx, id, 0, 0); return err }},
			{"Delete", func() error { return st.Delete(ctx, id) }},
		} {
			if err := call.make(); !refusesKey(err) {
				return failf("%s with the ID %q returned %v, want ErrInvalidID (invalid_argument): call store.CheckID first", call.name, id, err)
			}
		}
	}
	return nil
}

// lookalikes are IDs that differ only in case or in Unicode form, which a file
// system or a collation may take for one.
var lookalikes = []string{"Case", "case", "!case", "caf\u00e9", "cafe\u0301"}

// createLookalikes creates a Record under each of the lookalikes, none of which
// may be there because of one before it.
func createLookalikes(ctx context.Context, st store.Records) error {
	for _, id := range lookalikes {
		if _, err := st.Load(ctx, id); !errors.Is(err, record.ErrNotFound) {
			return failf("Load of %q before it exists returned %v, want ErrNotFound", id, err)
		}
		if err := st.Create(ctx, id, []record.Entry{checkpoint(id)}, header(id, 1)); err != nil {
			return fmt.Errorf("create %q: %w", id, err)
		}
	}
	return nil
}

// checkIDCase checks that IDs differ by their characters alone: "Case" and
// "case" are two Records whatever the case rules of a file system, and so are
// the two spellings of one accented letter.
func checkIDCase(ctx context.Context, open Open) error {
	st := open()
	if err := createLookalikes(ctx, st); err != nil {
		return err
	}
	for _, id := range lookalikes {
		log, err := open().Log(ctx, id, 0, 0)
		if err != nil {
			return fmt.Errorf("log of %q: %w", id, err)
		}
		if err := sameEntries(fmt.Sprintf("Log of %q", id), log, []record.Entry{checkpoint(id)}, ruleLog); err != nil {
			return err
		}
	}
	if err := st.Delete(ctx, "case"); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	if _, err := st.Load(ctx, "case"); !errors.Is(err, record.ErrNotFound) {
		return failf("Load of %q after its Delete returned %v, want ErrNotFound", "case", err)
	}
	if _, err := st.Load(ctx, "Case"); err != nil {
		return failf("Load of %q after the Delete of %q returned %w, want the Record", "Case", "case", err)
	}
	return nil
}

func checkUnknown(ctx context.Context, open Open) error {
	st := open()
	if _, err := st.Load(ctx, "missing"); !errors.Is(err, record.ErrNotFound) {
		return failf("Load of an unknown ID returned %v, want ErrNotFound", err)
	}
	if _, err := st.Log(ctx, "missing", 0, 0); !errors.Is(err, record.ErrNotFound) {
		return failf("Log of an unknown ID returned %v, want ErrNotFound", err)
	}
	if err := st.Append(ctx, "missing", 1, []record.Entry{fact(2, "a")}, header("missing", 2)); !errors.Is(err, record.ErrNotFound) {
		return failf("Append to an unknown ID returned %v, want ErrNotFound", err)
	}
	return nil
}

func checkCanceled(ctx context.Context, open Open) error {
	st := open()
	if _, err := create(ctx, st, "r1"); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := st.Append(canceled, "r1", 3, []record.Entry{fact(4, "a")}, header("r1", 4)); err == nil {
		return failf("Append with a canceled context succeeded, want an error: every call must honor ctx")
	}
	if _, err := st.Load(canceled, "r1"); err == nil {
		return failf("Load with a canceled context succeeded, want an error: every call must honor ctx")
	}
	loaded, err := st.Load(ctx, "r1")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}
	if loaded.Seq != 3 {
		return failf("Load after an Append with a canceled context returned Seq %d, want 3: a canceled call must write nothing", loaded.Seq)
	}
	return nil
}

// checkDeleteIsolated checks that Delete of one Record leaves the others, also
// the ones whose ID starts with its ID, and that a Record created again under
// the ID starts empty.
func checkDeleteIsolated(ctx context.Context, open Open) error {
	for _, id := range []string{"a", "ab", "a-b"} {
		if _, err := create(ctx, open(), id); err != nil {
			return fmt.Errorf("create %q: %w", id, err)
		}
	}
	if err := open().Delete(ctx, "a"); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	for _, id := range []string{"ab", "a-b"} {
		loaded, err := open().Load(ctx, id)
		if err != nil || loaded.Seq != 3 {
			return failf("Load of %q after Delete of \"a\" returned Seq %d, %v, want the Record whole: "+
				"Delete removes one Record, not the IDs that start with its ID", id, loaded.Seq, err)
		}
	}
	again := []record.Entry{checkpoint("again")}
	if err := open().Create(ctx, "a", again, withEpoch(header("a", 1), "epoch-again")); err != nil {
		return failf("Create of \"a\" after its Delete returned %v, want nil", err)
	}
	log, err := open().Log(ctx, "a", 0, 0)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	return sameEntries("Log of a Record created again", log, again, "nothing of the deleted Record is left")
}
