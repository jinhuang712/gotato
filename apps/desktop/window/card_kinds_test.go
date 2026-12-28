package window

import (
	"reflect"
	"slices"
	"testing"
)

// Each row of the deck answers all that is asked of a card, so that none is
// forgotten in one of the answers. The three readings alone have no speaks, since
// they always show.
func TestEveryCardIsWhole(t *testing.T) {
	always := []string{cardContext, cardCache, cardSpeed}
	seen := map[string]bool{}
	for _, kind := range cardDeck() {
		if seen[kind.name] || !knownCard(kind.name) {
			t.Errorf("the name %q is not that of one card", kind.name)
		}
		seen[kind.name] = true
		row := reflect.ValueOf(kind)
		for i := range row.NumField() {
			field := row.Type().Field(i).Name
			left := field == "speaks" && slices.Contains(always, kind.name)
			if field != "page" && row.Field(i).IsZero() != left {
				t.Errorf("%s leaves %s out: %v, want %v", kind.name, field, !left, left)
			}
		}
		if page := pageOf(kind.name); page.view == nil || page.title == "" || page.icon == nil {
			t.Errorf("%s has no whole page", kind.name)
		}
		if !slices.Contains(cardSizes[kind.place], kind.size) {
			t.Errorf("%s starts in %q at %q, which it does not have there", kind.name, kind.place, kind.size)
		}
	}
	if knownCard("no such card") {
		t.Error("a name that is none is a card")
	}
}
