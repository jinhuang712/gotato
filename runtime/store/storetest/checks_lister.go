package storetest

import (
	"context"
	"fmt"
	"slices"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// createAt creates a Record of one Entry, updated at a second of its own.
func createAt(ctx context.Context, st store.Records, id string, second int) error {
	if err := st.Create(ctx, id, []record.Entry{checkpoint("a")}, headerAt(id, 1, second)); err != nil {
		return fmt.Errorf("create %q: %w", id, err)
	}
	return nil
}

func checkList(ctx context.Context, open Open) error {
	st, lister, err := listerOf(open)
	if err != nil {
		return err
	}
	for _, r := range []struct {
		id     string
		second int
	}{{"older", 1}, {"newer", 3}, {"tie-b", 2}, {"tie-a", 2}} {
		if err := createAt(ctx, st, r.id, r.second); err != nil {
			return err
		}
	}
	last := headerAt("older", 2, 4)
	if err := st.Append(ctx, "older", 1, []record.Entry{fact(2, "a")}, last); err != nil {
		return fmt.Errorf("append: %w", err)
	}
	list, err := listAll(ctx, lister, 0)
	if err != nil {
		return err
	}
	if got, want := idsOf(list), []string{"older", "newer", "tie-a", "tie-b"}; !slices.Equal(got, want) {
		return failf("List returned %v, want %v: %s", got, want, ruleListOrder)
	}
	if diff := differ("Info", list[0], last.Info); diff != "" {
		return failf("List after an Append returned %s: List must return every field of the Info of the last write", diff)
	}
	return nil
}

func checkListNoLimit(ctx context.Context, open Open) error {
	st, lister, err := listerOf(open)
	if err != nil {
		return err
	}
	for second, id := range []string{"first", "last"} {
		if err := createAt(ctx, st, id, second+1); err != nil {
			return err
		}
	}
	page, err := lister.List(ctx, store.ListQuery{})
	if err != nil || len(page.Infos) == 0 || page.Infos[0].ID != "last" {
		return failf("List with no Limit returned %+v, %v, want a page that starts with the Record updated last", page, err)
	}
	return nil
}

func checkListPaging(ctx context.Context, open Open) error {
	st, lister, err := listerOf(open)
	if err != nil {
		return err
	}
	// Two Records share an update time, so the cursor must break ties.
	updated := []int{9, 8, 7, 7, 5, 4, 3}
	for i, second := range updated {
		if err := createAt(ctx, st, fmt.Sprintf("r%d", i), second); err != nil {
			return err
		}
	}
	all, err := listAll(ctx, lister, 0)
	if err != nil {
		return err
	}
	want := idsOf(all)
	if len(want) != len(updated) {
		return failf("List returned %d Records (%v), want %d: %s", len(want), want, len(updated), ruleListPages)
	}
	for _, limit := range []int{1, 2, 3, 6, 7, 100} {
		got, err := listAll(ctx, lister, limit)
		if err != nil {
			return err
		}
		if !slices.Equal(idsOf(got), want) {
			return failf("List walked with Limit %d returned %v, want %v: %s", limit, idsOf(got), want, ruleListPages)
		}
	}
	return nil
}

func checkListBadCursor(ctx context.Context, open Open) error {
	st, lister, err := listerOf(open)
	if err != nil {
		return err
	}
	if _, err := create(ctx, st, "r1"); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if page, err := lister.List(ctx, store.ListQuery{Cursor: "%%% not a cursor %%%"}); !models.IsCode(err, models.CodeInvalidArgument) {
		return failf("List with a Cursor the store did not make returned %+v, %v, want invalid_argument", page, err)
	}
	return nil
}

// checkListAfterDelete checks that Delete takes a Record out of the listing,
// and that IDs that differ only in case or Unicode form are listed apart.
func checkListAfterDelete(ctx context.Context, open Open) error {
	st, lister, err := listerOf(open)
	if err != nil {
		return err
	}
	if err := createLookalikes(ctx, st); err != nil {
		return err
	}
	if err := st.Delete(ctx, "case"); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	list, err := listAll(ctx, lister, 0)
	if err != nil {
		return err
	}
	want := slices.DeleteFunc(slices.Sorted(slices.Values(lookalikes)), func(id string) bool { return id == "case" })
	if got := slices.Sorted(slices.Values(idsOf(list))); !slices.Equal(got, want) {
		return failf("List after the Delete of %q returned %q, want %q", "case", got, want)
	}
	return nil
}
