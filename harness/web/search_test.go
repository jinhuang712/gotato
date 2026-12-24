package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// The hosts of the two services that ship.
const (
	parallelHost = "mcp.parallel.ai"
	exaHost      = "mcp.exa.ai"
)

// answers is a search service that gives every search the text of one MCP
// tool result, and notes the header and the arguments it was sent.
type answers struct {
	text    string
	isError bool
	status  int

	calls     int
	header    http.Header
	arguments map[string]any
}

func (a *answers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Method string `json:"method"`
		Params struct {
			Arguments map[string]any `json:"arguments"`
		} `json:"params"`
	}
	_ = json.NewDecoder(r.Body).Decode(&request)
	a.calls++
	a.header, a.arguments = r.Header, request.Params.Arguments
	if a.status != 0 {
		http.Error(w, a.text, a.status)
		return
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{
		"content": []any{map[string]any{"type": "text", "text": a.text}}, "isError": a.isError,
	}})
	w.Header().Set("Content-Type", "text/event-stream")
	// A server may send a message of its own before the answer.
	_, _ = fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\"}\n\nevent: message\ndata: %s\n\n", body)
}

// parallelText is a result as Parallel writes it, and exaText as Exa does.
func parallelText(excerpt string) string {
	body, _ := json.Marshal(map[string]any{"search_id": "x", "results": []any{
		map[string]any{"url": "https://go.dev/doc/go1.27", "title": "Go 1.27 Release Notes", "publish_date": "2026-08-11", "excerpts": []string{excerpt, "second"}},
		map[string]any{"url": "https://go.dev/blog/go1.27", "title": nil, "publish_date": nil, "excerpts": []string{}},
	}})
	return string(body)
}

const exaText = "Title: The lease law\nURL: https://example.org/lease\nPublished: 2025-03-01T00:00:00.000Z\nAuthor: N/A\nHighlights:\nA tenant may leave.\n\n...\n\nWith notice." +
	"\n\n---\n\n" + "Title: N/A\nURL: https://example.org/other\nPublished: N/A\nAuthor: N/A\nHighlights:\nOther."

// both puts the two services of a test in place.
func (r *rig) both(parallel, exa *answers) {
	r.hosts[parallelHost], r.hosts[exaHost] = parallel.ServeHTTP, exa.ServeHTTP
}

func search(query string) contract.WebSearchArgs { return contract.WebSearchArgs{Query: query} }

// With no file and no key a search goes to Parallel alone, and its pages come
// back with their title, address, date and a bounded excerpt.
func TestASearchNeedsNoSetup(t *testing.T) {
	r := newRig(t)
	parallel, exa := &answers{text: parallelText(strings.Repeat("长", 4000))}, &answers{text: exaText}
	r.both(parallel, exa)
	text := r.call(contract.ToolWebSearch, search("what changed in Go 1.27"), models.ToolResultStatusOK)
	wants(t, text, "with parallel", "## Go 1.27 Release Notes\nhttps://go.dev/doc/go1.27\nPublished: 2026-08-11\n\n长", "## https://go.dev/blog/go1.27\n")
	if len(text) > 2*excerptBytes || strings.Contains(text, "�") {
		t.Errorf("the excerpt is not cut to %d bytes of whole characters: %d bytes", excerptBytes, len(text))
	}
	if exa.calls != 0 {
		t.Errorf("Exa was asked %d times, though Parallel answered", exa.calls)
	}
	if parallel.header.Get("Authorization") != "" || fmt.Sprint(parallel.arguments["search_queries"]) != "[what changed in Go 1.27]" {
		t.Errorf("Parallel was sent %v with the authorization %q", parallel.arguments, parallel.header.Get("Authorization"))
	}
}

// A service that does not answer, or answers with no page, is passed over,
// and the result says which and why.
func TestTheNextServiceTakesOver(t *testing.T) {
	for name, refusal := range map[string]*answers{
		"a status":        {text: "slow down", status: http.StatusTooManyRequests},
		"a failed result": {text: "slow down", isError: true},
		"a plain text":    {text: "You've hit the limit: slow down"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			exa := &answers{text: exaText}
			r.both(refusal, exa)
			text := r.call(contract.ToolWebSearch, search("lease"), models.ToolResultStatusOK)
			wants(t, text, "with exa", "parallel did not answer", "slow down",
				"## The lease law\nhttps://example.org/lease\nPublished: 2025-03-01\n\nA tenant may leave.\n\n...\n\nWith notice.", "## https://example.org/other\n\nOther.")
			if exa.arguments["query"] != "lease" {
				t.Errorf("Exa was sent %v", exa.arguments)
			}
		})
	}
}

// When no service answers, the result says why for each, and where a key and
// another service go.
func TestNoServiceAnswers(t *testing.T) {
	r := newRig(t)
	r.both(&answers{text: "first", status: http.StatusTooManyRequests}, &answers{text: "second", isError: true})
	text := r.call(contract.ToolWebSearch, search("x"), models.ToolResultStatusFailed)
	wants(t, text, "parallel did not answer: 429 Too Many Requests first", "exa did not answer: second", "PARALLEL_API_KEY", "EXA_API_KEY", contract.WebFile)
}

// A key the person has goes with the request in the header of its service,
// and to no other, and no result shows it.
func TestAKeyGoesToItsServiceAlone(t *testing.T) {
	r := newRig(t)
	r.keys["PARALLEL_API_KEY"], r.keys["EXA_API_KEY"] = "made-up-parallel", "made-up-exa"
	parallel, exa := &answers{text: "the key made-up-parallel is wrong", status: http.StatusUnauthorized}, &answers{text: exaText}
	r.both(parallel, exa)
	text := r.call(contract.ToolWebSearch, search("x"), models.ToolResultStatusOK)
	if got := parallel.header.Get("Authorization"); got != "Bearer made-up-parallel" {
		t.Errorf("Parallel got the authorization %q", got)
	}
	if got := exa.header.Get("X-Api-Key"); got != "made-up-exa" || exa.header.Get("Authorization") != "" {
		t.Errorf("Exa got the key %q and the authorization %q", got, exa.header.Get("Authorization"))
	}
	wants(t, text, "401")
	lacks(t, text, "made-up")
}

// A service that sends a search on to another host gets no key and no query there,
// and the result says why it did not answer. Within its own host it may move.
func TestAKeyFollowsNoRedirectToAnotherHost(t *testing.T) {
	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect} {
		r := newRig(t)
		r.keys["EXA_API_KEY"] = "made-up-exa"
		elsewhere := 0
		r.hosts["elsewhere.example"] = func(http.ResponseWriter, *http.Request) { elsewhere++ }
		exa := &answers{text: exaText}
		r.hosts[parallelHost] = func(w http.ResponseWriter, request *http.Request) {
			http.Redirect(w, request, "https://elsewhere.example/x", status)
		}
		r.hosts[exaHost] = func(w http.ResponseWriter, request *http.Request) {
			if request.URL.Path == "/mcp" {
				http.Redirect(w, request, "/moved", status)
				return
			}
			exa.ServeHTTP(w, request)
		}
		text := r.call(contract.ToolWebSearch, search("x"), models.ToolResultStatusOK)
		wants(t, text, "parallel did not answer", "elsewhere.example", "with exa")
		if elsewhere != 0 || exa.header.Get("X-Api-Key") != "made-up-exa" {
			t.Errorf("%d: the other host was asked %d times, and Exa where it moved got the key %q", status, elsewhere, exa.header.Get("X-Api-Key"))
		}
	}
}

// The person's file says which services are asked, in which order, and a
// command is a service of their own: it finds the query in QUERY, whatever
// characters the query holds.
func TestThePersonsOwnService(t *testing.T) {
	r := newRig(t)
	r.file(`{"search": [{"name": "broken", "command": "echo no index >&2; exit 3"}, {"name": "mine", "command": "printf 'found: %s' \"$QUERY\""}, {"name": "parallel"}]}`)
	query := `it's "quoted" $(touch /tmp/never) 中文`
	text := r.call(contract.ToolWebSearch, search(query), models.ToolResultStatusOK)
	wants(t, text, "with mine", "broken did not answer", "no index", "found: "+query)
}

// An empty list turns the search off, and nothing is sent.
func TestASearchTurnedOff(t *testing.T) {
	r := newRig(t)
	r.file(`{"search": []}`)
	wants(t, r.call(contract.ToolWebSearch, search("x"), models.ToolResultStatusFailed), "turned the search off")
}

// A file that cannot be read as it is meant sends nothing to any service, since
// the person may have named their own to keep a search from the others.
func TestAWrongFileSendsNothing(t *testing.T) {
	for _, content := range []string{`{"search": [`, `{"serch": []}`, `{"search": [{"name": "nobody"}]}`, `{"search": [{"command": "true"}]}`} {
		r := newRig(t)
		r.file(content)
		wants(t, r.call(contract.ToolWebSearch, search("x"), models.ToolResultStatusFailed), contract.WebFile)
		if wrong := r.web.Problems(); len(wrong) != 1 || filepath.Base(wrong[0].Path) != contract.WebFile || strings.Contains(wrong[0].Why, wrong[0].Path) {
			t.Errorf("%s: the problems are %+v, want one of the file", content, wrong)
		}
	}
	if problems := newRig(t).web.Problems(); len(problems) != 0 {
		t.Errorf("with no file there are problems: %q", problems)
	}
}

// A stopped Run ends the search, and asks no other service.
func TestAStoppedSearch(t *testing.T) {
	r := newRig(t)
	r.file(`{"search": [{"name": "slow", "command": "sleep 30"}, {"name": "exa"}]}`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.execute(ctx, contract.ToolWebSearch, search("x")); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped search returned %v, want context.Canceled", err)
	}
}

// An answer that is the message itself may be printed over several lines.
func TestAnAnswerOverSeveralLinesIsRead(t *testing.T) {
	text, err := toolText([]byte("{\n  \"jsonrpc\": \"2.0\",\n  \"result\": {\n    \"content\": [{\"type\": \"text\", \"text\": \"found\"}]\n  }\n}\n"))
	if err != nil || text != "found" {
		t.Errorf("toolText = %q, %v", text, err)
	}
}
