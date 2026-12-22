package core

import (
	"context"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestBM25RanksTheBestMatchFirst(t *testing.T) {
	t.Parallel()
	specs := []models.ToolSpec{
		{ID: "mail.send", Description: "Send an email message to a recipient"},
		{ID: "orders.refund", Description: "Refund a payment for an order"},
		{ID: "orders.lookup", Description: "Look up one order by its number"},
		{ID: "files.read", Description: "Read a file from disk"},
	}
	rank := func(query string) []string {
		ids, err := bm25Searcher{}.Search(context.Background(), query, specs)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if got := rank("refund a payment"); len(got) == 0 || got[0] != "orders.refund" {
		t.Errorf("refund a payment = %v", got)
	}
	if got := rank("email"); !slices.Equal(got, []string{"mail.send"}) {
		t.Errorf("email = %v", got)
	}
	// A term in the ID outweighs the same term in a description.
	if got := rank("order"); len(got) < 2 || got[0] == "mail.send" {
		t.Errorf("order = %v", got)
	}
	if got := rank("lookup"); len(got) == 0 || got[0] != "orders.lookup" {
		t.Errorf("lookup = %v", got)
	}
	if got := rank("zebra"); len(got) != 0 {
		t.Errorf("zebra = %v, want no match", got)
	}
	if got := rank("   "); len(got) != 0 {
		t.Errorf("a blank query = %v", got)
	}
	// The same input ranks the same way every time.
	if a, b := rank("order payment"), rank("order payment"); !slices.Equal(a, b) {
		t.Errorf("rank is not deterministic: %v %v", a, b)
	}
}
