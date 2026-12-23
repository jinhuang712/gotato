package host_test

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/runtime/store"
)

// listAll returns every Record of a Store's listing, paging through it.
func listAll(ctx context.Context, st store.Store) ([]record.Info, error) {
	lister, ok := st.Records.(store.Lister)
	if !ok {
		return nil, errors.New("the Records do not list")
	}
	var all []record.Info
	var q store.ListQuery
	for {
		page, err := lister.List(ctx, q)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Infos...)
		if page.Next == "" {
			return all, nil
		}
		q.Cursor = page.Next
	}
}
