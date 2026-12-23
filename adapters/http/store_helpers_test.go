package http_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// claimOf is the Claim that the facts of a stored Session last name, read
// through the store: the Runner's Record answers a Document, which has none.
func claimOf(t *testing.T, st store.Store, id string) record.Claim {
	t.Helper()
	rec, err := store.View(context.Background(), st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Claim()
}
