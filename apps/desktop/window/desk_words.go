package window

import (
	"slices"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// This file finds what changed within a line, which the page of the files marks.

const (
	// wordsMost is the most words of a line that are compared, and wordsAlike how much
	// of the longer one of two lines stands in the other where one became the other.
	wordsMost  = 400
	wordsAlike = 0.4
)

// lineWords cuts a line into names, numbers and single signs.
func lineWords(line string) []string {
	var out []string
	named := false
	for _, r := range line {
		name := r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
		if name && named {
			out[len(out)-1] += string(r)
		} else {
			out = append(out, string(r))
		}
		named = name
	}
	return out
}

// changedWords is where a line differs from the one on the other side: nowhere, when
// the two have too little in common to be one line that changed.
func changedWords(line, beside string) []textPlace {
	mine, other := lineWords(line), lineWords(beside)
	// [LIVENESS] a line as long as a file, as minified code has, would compare every pair of its words.
	if beside == "" || len(mine) > wordsMost || len(other) > wordsMost {
		return nil
	}
	var places []textPlace
	lengths := diffLengths(mine, other)
	shared, letters := 0, 0
	for x, y := 0, 0; x < len(mine) || y < len(other); {
		i, j := nextMatch(mine, other, lengths, x, y)
		if from := letters; i > x {
			letters += lettersIn(mine[x:i])
			places = append(places, textPlace{from, letters})
		}
		same := commonLines(mine[i:], other[j:])
		shared += inkIn(mine[i : i+same])
		letters += lettersIn(mine[i : i+same])
		x, y = i+same, j+same
	}
	if float32(shared) < wordsAlike*float32(max(inkIn(mine), inkIn(other))) {
		return nil
	}
	return trimmedPlaces([]rune(line), joinedPlaces([]rune(line), places))
}

// lettersIn counts the letters of words, and inkIn those that are no space.
func lettersIn(words []string) int { return len([]rune(strings.Join(words, ""))) }

func inkIn(words []string) int {
	n := 0
	for _, r := range strings.Join(words, "") {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// joinedPlaces makes one place of two that a single letter or only spaces part, so that
// a changed expression is one mark and not many.
func joinedPlaces(line []rune, places []textPlace) []textPlace {
	var out []textPlace
	for _, p := range places {
		if last := len(out) - 1; last >= 0 {
			between := line[out[last].to:p.from]
			if len(between) == 1 || !slices.ContainsFunc(between, func(r rune) bool { return !unicode.IsSpace(r) }) {
				out[last].to = p.to
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// trimmedPlaces leaves the space around the words of a place out, but not a place of
// nothing else.
func trimmedPlaces(line []rune, places []textPlace) []textPlace {
	for i, p := range places {
		if strings.TrimSpace(string(line[p.from:p.to])) == "" {
			continue
		}
		for unicode.IsSpace(line[p.from]) {
			p.from++
		}
		for unicode.IsSpace(line[p.to-1]) {
			p.to--
		}
		places[i] = p
	}
	return places
}

// groundSpans lays a ground under places of a line, whose runs keep their colors.
func groundSpans(spans []ui.Span, places []textPlace, ground func(place int) s.Color) []ui.Span {
	if len(places) == 0 {
		return spans
	}
	var out []ui.Span
	at := 0
	for _, span := range spans {
		for letters := []rune(span.Text); len(letters) > 0; {
			place, end := stretchAt(places, at, at+len(letters))
			piece := span
			piece.Text = string(letters[:end-at])
			if place >= 0 {
				// Each place is a group of its own, whose two ends alone are round.
				piece.Style, piece.Box = s.Of(span.Style, s.Background(ground(place)), s.Radius(markRadius)), uint32(place+1)
			}
			out = append(out, piece)
			letters, at = letters[end-at:], end
		}
	}
	return out
}

// stretchAt is the place that holds a letter of a line, or -1, and where the letters
// that are alike in this end, which is at end at the latest.
func stretchAt(places []textPlace, at, end int) (place, to int) {
	for i, p := range places {
		if at < p.from {
			return -1, min(p.from, end)
		}
		if at < p.to {
			return i, min(p.to, end)
		}
	}
	return -1, end
}

// partners gives each line of a diff that was removed the one that took its place, and
// each of those the one it took it from. A line with none has "".
func partners(rows []diffRow) []string {
	out := make([]string, len(rows))
	for at := 0; at < len(rows); {
		removed := runOf(rows, at, diffRemoved)
		added := runOf(rows, at+removed, diffAdded)
		for i := range min(removed, added) {
			out[at+i], out[at+removed+i] = rows[at+removed+i].text, rows[at+i].text
		}
		at += max(removed+added, 1)
	}
	return out
}
