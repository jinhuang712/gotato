package window

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// textRun is a run of a text that a search looked in: marked when it is the
// text looked for, and now when it is the current match of the find field too.
type textRun struct {
	text        string
	marked, now bool
}

// markedRuns cuts text into runs, marking each place that holds one of
// needles with no regard to case, skipping overlapping words. Lower case
// keeps the number of letters, so a place found in the text in lower case is
// cut from the text by its letters.
func markedRuns(text string, needles ...string) []textRun {
	runes, lower := []rune(text), []rune(strings.ToLower(text))
	places := matchPlaces(lower, needles)
	if len(places) == 0 {
		return []textRun{{text: text}}
	}
	var runs []textRun
	from := 0
	for _, p := range places {
		if p.from > from {
			runs = append(runs, textRun{text: string(runes[from:p.from])})
		}
		runs = append(runs, textRun{text: string(runes[p.from:p.to]), marked: true})
		from = p.to
	}
	if from < len(runes) {
		runs = append(runs, textRun{text: string(runes[from:])})
	}
	return runs
}

// textPlace is a place in a text, from one letter up to another.
type textPlace struct{ from, to int }

// matchPlaces is where lower holds one of needles: of two that overlap the
// first, and the longest of those that start together, as MyGo's TextHighlight
// has it in replies.
func matchPlaces(lower []rune, needles []string) []textPlace {
	var places []textPlace
	for _, n := range needles {
		if needle := []rune(strings.ToLower(n)); len(needle) > 0 {
			places = appendNeedlePlaces(places, lower, needle)
		}
	}
	slices.SortFunc(places, func(a, b textPlace) int {
		return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(b.to, a.to))
	})
	end := 0
	return slices.DeleteFunc(places, func(p textPlace) bool {
		if p.from < end {
			return true
		}
		end = p.to
		return false
	})
}

// appendNeedlePlaces appends every non-overlapping occurrence of needle in
// lower to places.
func appendNeedlePlaces(places []textPlace, lower, needle []rune) []textPlace {
	for i := 0; i+len(needle) <= len(lower); {
		if !slices.Equal(lower[i:i+len(needle)], needle) {
			i++
			continue
		}
		places = append(places, textPlace{i, i + len(needle)})
		i += len(needle)
	}
	return places
}

// foundRuns cuts text of the item id into runs, marking each match of spot
// and its current one. before is the text of the item that comes before it,
// whose matches count first.
func foundRuns(spot findSpot, id, before, text string) []textRun {
	if spot.query == "" {
		return []textRun{{text: text}}
	}
	needles := spot.needles()
	runs := markedRuns(text, needles...)
	nth := len(matchPlaces([]rune(strings.ToLower(before)), needles))
	for i, r := range runs {
		if r.marked {
			runs[i].now = spot.item == id && spot.nth == nth
			nth++
		}
	}
	return runs
}

// foundSpans is text of the item id with each match of the find field
// marked, the current one more strongly, as foundRuns cuts it. With
// nothing to find, it is text alone.
func (k kit) foundSpans(spot findSpot, id, before, text string) []ui.Span {
	runs := foundRuns(spot, id, before, text)
	spans := make([]ui.Span, len(runs))
	for i, r := range runs {
		spans[i] = ui.Span{Text: r.text}
		switch {
		case r.now:
			spans[i].Style = s.Of(s.Background(k.look.foundNow), s.Radius(markRadius))
		case r.marked:
			spans[i].Style = s.Of(s.Background(k.look.found), s.Radius(markRadius))
		}
	}
	return spans
}
