package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The line under the field says what a search looks in before one is made,
// what it found in conversations and matches, what the filters hide, or why
// it could not look.
func TestTheSummaryOfASearch(t *testing.T) {
	two := []contract.SessionFound{{Count: 3}, {Count: 0}}
	cases := []struct {
		found  searchFound
		shown  []contract.SessionFound
		listed int
		want   string
	}{
		{searchFound{}, nil, 0, ""},
		{searchFound{text: "refund"}, two, 2, "2 conversations, 3 matches"},
		{searchFound{text: "refund"}, []contract.SessionFound{{Count: 1}}, 1, "1 conversation, 1 match"},
		{searchFound{text: "refund"}, two, 5, "2 conversations, 3 matches; the filters hide 3 more"},
		{searchFound{text: "refund"}, two, 1202, "2 conversations, 3 matches; the filters hide 1,200 more"},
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
