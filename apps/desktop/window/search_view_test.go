package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The line under the field says what a search looks in before one is made,
// what it found in conversations and matches, or why it could not look.
func TestTheSummaryOfASearch(t *testing.T) {
	cases := []struct {
		found searchFound
		shown []contract.SessionFound
		want  string
	}{
		{searchFound{}, nil, "Finds a conversation by its title, or by what you or the Agent said in it."},
		{searchFound{text: "refund"}, []contract.SessionFound{{Count: 3}, {Count: 0}}, "2 conversations, 3 matches"},
		{searchFound{text: "refund"}, []contract.SessionFound{{Count: 1}}, "1 conversation, 1 match"},
		{searchFound{text: "refund"}, nil, "No conversation holds “refund”."},
		{searchFound{text: "refund", failed: "The Daemon did not answer."}, nil, "The Daemon did not answer."},
	}
	for _, c := range cases {
		if got := summaryOf(c.found, c.shown); got != c.want {
			t.Errorf("summaryOf(%+v) = %q, want %q", c.found, got, c.want)
		}
	}
}
