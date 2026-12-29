package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The line under the field says nothing before a search is made, then what it
// found: the matches in messages, or that titles alone hold the text, how many
// conversations the filters hide, or why it could not look.
func TestTheSummaryOfASearch(t *testing.T) {
	two := []contract.SessionFound{{Count: 3}, {Count: 0}}
	titles := []contract.SessionFound{{}, {}}
	cases := []struct {
		found  searchFound
		shown  []contract.SessionFound
		listed int
		want   string
	}{
		{searchFound{}, nil, 0, ""},
		{searchFound{text: "refund"}, two, 2, "2 conversations · 3 matches in messages"},
		{searchFound{text: "refund"}, []contract.SessionFound{{Count: 1}}, 1, "1 conversation · 1 match in messages"},
		{searchFound{text: "refund"}, two, 5, "2 conversations · 3 matches in messages · 3 hidden"},
		{searchFound{text: "refund"}, two, 1202, "2 conversations · 3 matches in messages · 1,200 hidden"},
		{searchFound{text: "refund"}, titles[:1], 1, "1 conversation · Title match"},
		{searchFound{text: "refund"}, titles, 2, "2 conversations · Title matches"},
		{searchFound{text: "refund"}, titles[:1], 3, "1 conversation · Title match · 2 hidden"},
		{searchFound{text: "refund"}, nil, 4, "The filters hide the 4 conversations found."},
		{searchFound{text: "refund"}, nil, 0, "No conversation holds “refund”."},
		{searchFound{text: "refund", by: contract.SaidByPerson}, nil, 0, "You said “refund” in no conversation."},
		{searchFound{text: "refund", by: contract.SaidByAgent}, nil, 0, "The Agent said “refund” in no conversation."},
		{searchFound{text: "refund", failed: "The Daemon did not answer."}, nil, 0, "The Daemon did not answer."},
	}
	for _, c := range cases {
		if got := summaryOf(c.found, c.shown, c.listed); got != c.want {
			t.Errorf("summaryOf(%+v, %d listed) = %q, want %q", c.found, c.listed, got, c.want)
		}
	}
}
