package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// The ledger holds the pages fetched and the searches made by calls that
// ended ok, each once, in the order of first use; an address with no scheme is
// read as https, as the tool reads it. What a Session that went back left
// behind still counts, as the files read do.
func TestLedgerHoldsTheWeb(t *testing.T) {
	q := newSeq()
	ok := models.ToolResultStatusOK
	calls := []models.ToolCall{
		call(t, "c1", contract.ToolWebSearch, contract.WebSearchArgs{Query: "go generics"}),
		call(t, "c2", contract.ToolWebFetch, contract.WebFetchArgs{URL: "https://go.dev/doc"}),
		call(t, "c3", contract.ToolWebFetch, contract.WebFetchArgs{URL: " go.dev/doc "}),
		call(t, "c4", contract.ToolWebFetch, contract.WebFetchArgs{URL: "https://example.test/gone"}),
		call(t, "c5", contract.ToolWebSearch, contract.WebSearchArgs{Query: "go generics"}),
		call(t, "c6", contract.ToolWebSearch, contract.WebSearchArgs{Query: "rust traits"}),
		call(t, "c7", contract.ToolWebFetch, contract.WebFetchArgs{URL: "http://example.test/a"}),
		call(t, "c8", contract.ToolWebFetch, contract.WebFetchArgs{}),
	}
	events := []core.Event{core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", calls...)}}
	titles := map[models.ToolCallID]string{"c2": "Go docs\nwith a second line", "c3": "Another title", "c7": ""}
	for _, c := range calls {
		status := ok
		if c.ID == "c4" {
			status = models.ToolResultStatusFailed
		}
		meta := map[string]string{}
		if title := titles[c.ID]; title != "" {
			meta[contract.MetaTitle] = title
		}
		events = append(events, toolRun(q, c.ID, c.ToolID, status, "", meta)...)
	}
	events = append(events, core.SessionRewound{Header: q.stored(), Kept: 0})
	l := fold(events).Ledger()
	want := []timeline.Source{{Words: "go generics"}, {Address: "https://go.dev/doc", Title: "Go docs"}, {Words: "rust traits"}, {Address: "http://example.test/a"}}
	if !slices.Equal(l.Sources, want) {
		t.Errorf("sources = %+v, want %+v", l.Sources, want)
	}
}
