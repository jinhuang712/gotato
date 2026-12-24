package window

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/timeline"
)

func TestSessionDiffCoordinates(t *testing.T) {
	got := sessionDiff([]timeline.FileEdit{
		{Kind: timeline.FileEditCreate, After: "a\n"},
		{Kind: timeline.FileEditRewrite, Before: "a\n", After: "b\n"},
		{Kind: timeline.FileEditReplace, Before: "b", After: "c", ReplaceAll: true},
		{Kind: timeline.FileEditAppend, After: "tail"},
		{Kind: timeline.FileEditUnknown},
	})
	want := []diffRow{
		{kind: diffNote, text: "1  ·  New file"},
		{kind: diffAdded, after: 1, text: "a"},
		{kind: diffNote, text: "2  ·  Compared with previous write"},
		{kind: diffRemoved, before: 1, text: "a"},
		{kind: diffAdded, after: 1, text: "b"},
		{kind: diffNote, text: "3  ·  Replace all · excerpt"},
		{kind: diffRemoved, text: "b"},
		{kind: diffAdded, text: "c"},
		{kind: diffNote, text: "4  ·  Appended text"},
		{kind: diffAdded, text: "tail"},
		{kind: diffNote, text: "5  ·  No recorded diff for this change"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("session changes: %+v", got)
	}
}

// The list of a diff scrolls as far as its widest line, which is not the one of the
// most bytes: an accent takes two of them and no more room.
func TestTheWidestLineOfADiff(t *testing.T) {
	plain, accents, wide := strings.Repeat("a", 60), strings.Repeat("é", 40), strings.Repeat("字", 35)
	if got := widestText([]diffRow{{text: accents}, {text: plain}}); got != plain {
		t.Errorf("the widest of 60 letters and 40 accents is %q", got)
	}
	if got := widestText([]diffRow{{text: plain}, {text: wide}}); got != wide {
		t.Errorf("the widest of 60 letters and 35 wide signs is %q", got)
	}
}

// A comparison that took too long says so, and not that there is no HEAD.
func TestAComparisonThatTookTooLongSaysSo(t *testing.T) {
	if got := noDiff(context.DeadlineExceeded); len(got) != 1 || got[0].text != "The comparison took too long" {
		t.Errorf("the diff says %+v", got)
	}
}
