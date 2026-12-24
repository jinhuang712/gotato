// Package softceiling works out the soft ceiling that best balances what a
// person's own work would have cost and how often it would have been compacted.
// It reads the Events of their Sessions, measures what the model reads again
// after a compaction, and plays the requests again at each size with the
// model's prices. It asks nobody for a number, and keeps counts alone, none of
// the text.
package softceiling

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

const (
	// stretch is how many requests after a compaction count as catching up.
	stretch = 20
	// usualFrom is how many requests after a compaction a usual stretch starts
	// at the earliest.
	usualFrom = 50
)

// History is what one Session says of the person's work: the size of each
// request, and what its Tool Results read again.
type History struct {
	requests []request
}

// request is one request to a model.
type request struct {
	model string
	// gap is the time since the request before ended.
	gap time.Duration
	// prompt and out are the tokens it sent and got. front is the part of prompt
	// that is the instruction and the tools, which no compaction shortens, and
	// again the tokens of its Tool Results that the model had read before. All
	// are in the provider's tokens: the last two are estimates at the rate it
	// counted the request.
	prompt, out, front, again float64
	// startsRun marks the first request of a Run, afterCompaction one that
	// follows a compaction, and startsAnew one that does not go on from the
	// request before it: the first, and one sent after the Session went back.
	startsRun, afterCompaction, startsAnew bool
}

// Read reads a Session's stored Events, in order. whole gives the ID of a model
// that a Session stored before IDs named providers kept without one.
func Read(events []core.Event, whole func(model string) string) History {
	r := reader{whole: whole, calls: map[models.ToolCallID]float64{}, known: map[string]bool{}}
	r.next.startsAnew = true
	for _, event := range events {
		r.see(event)
	}
	return r.History
}

// reader builds a History from Events.
type reader struct {
	History

	whole func(model string) string
	// created is when the Session was. A fork holds the Events of the Session
	// it was made from, which are older and counted there.
	created, ended time.Time
	model          string
	// next is the request under way, and used follows what it used. Until the
	// provider's count of it says their rate, fixed and total are the estimates
	// of its front and of all of it, and again that of what its Tool Results
	// read again.
	next                request
	used                timeline.RequestUsage
	fixed, total, again int
	// calls holds, by call, the share of what it names that was named before,
	// and known every file and page a call named.
	calls map[models.ToolCallID]float64
	known map[string]bool
}

func (r *reader) see(event core.Event) {
	r.used.Apply(event)
	switch e := event.(type) {
	case core.SessionCreated:
		r.created = e.CreatedAt
		r.profile(e.Metadata[contract.SessionAgent])
	case core.MetadataChanged:
		if e.Key == contract.SessionAgent {
			r.profile(e.Value)
		}
	case core.RunStarted:
		r.next.startsRun = true
	case core.SessionRewound:
		r.next.startsAnew = true
	case core.CompactionEnded:
		// A merge alone closes nothing the model was working with.
		if e.Compaction != nil && len(e.Compaction.Merged) == 0 {
			r.next.afterCompaction = true
		}
	case core.TurnStarted:
		if !r.ended.IsZero() {
			r.next.gap = e.Time.Sub(r.ended)
		}
	case core.ContextBuilt:
		r.built(e.Parts)
	case core.ReplyEnded:
		r.called(e.Message.ToolCalls)
	case core.ToolResultCommitted:
		r.answered(e.Message)
	case core.TurnEnded:
		r.turn(e)
	}
}

func (r *reader) profile(name string) {
	if name != "" {
		model, _ := contract.ParseProfile(name)
		r.model = r.whole(model)
	}
}

// built sums the parts of the request under way, and those no compaction
// shortens. A request built again in its Turn replaces the one before.
func (r *reader) built(parts []core.ContextPart) {
	r.fixed, r.total = 0, 0
	for _, part := range parts {
		r.total += part.Tokens
		if part.Kind.Group() == core.ContextGroupFixed {
			r.fixed += part.Tokens
		}
	}
}

// turn ends the request under way.
func (r *reader) turn(e core.TurnEnded) {
	r.ended = e.Time
	done := r.next
	used := r.used.Used()
	if used.InputTokens == 0 {
		// A Turn that failed sent nothing the model counted; the next one goes on from where it stood.
		return
	}
	rate := timeline.TokenRateOf(used.InputTokens, r.total)
	done.front, done.again = float64(rate.Tokens(r.fixed)), float64(rate.Tokens(r.again))
	r.again = 0
	copied := e.Time.Before(r.created)
	r.next = request{startsAnew: copied}
	if copied {
		return
	}
	done.model, done.prompt, done.out = r.model, float64(used.InputTokens), float64(used.OutputTokens)
	r.requests = append(r.requests, done)
}

// fileName finds the names of files in a command.
var fileName = regexp.MustCompile(`[\w./~-]*[\w-]\.[A-Za-z]\w{0,7}\b`)

// called notes what each call names, and how much of it was named before.
func (r *reader) called(calls []models.ToolCall) {
	for _, call := range calls {
		names, known := namesOf(call), 0
		for _, name := range names {
			if r.known[name] {
				known++
			}
		}
		for _, name := range names {
			r.known[name] = true
		}
		switch {
		case call.ToolID == ref.ReadResult || call.ToolID == ref.ReadSegment:
			r.calls[call.ID] = 1
		case known > 0:
			r.calls[call.ID] = float64(known) / float64(len(names))
		}
	}
}

// namesOf are the files and the pages a call names. A file goes by its last
// name, since a command and a tool may write its path in two ways.
func namesOf(call models.ToolCall) []string {
	// The keys of contract.ReadArgs and its kin, contract.BashArgs and contract.WebFetchArgs.
	var args struct {
		Path    string `json:"path"`
		Command string `json:"command"`
		URL     string `json:"url"`
	}
	if json.Unmarshal(call.Arguments, &args) != nil {
		return nil
	}
	var names []string
	switch call.ToolID {
	case contract.ToolBash:
		for _, name := range fileName.FindAllString(args.Command, -1) {
			names = append(names, path.Base(name))
		}
	case contract.ToolRead, contract.ToolWrite, contract.ToolEdit, contract.ToolView:
		names = []string{path.Base(args.Path)}
	case contract.ToolWebFetch:
		names = []string{args.URL}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// answered counts what a Tool Result read again.
func (r *reader) answered(m models.Message) {
	result := m.ToolResult
	if result == nil {
		return
	}
	share := r.calls[result.CallID]
	delete(r.calls, result.CallID)
	parts := m.Parts
	if len(parts) == 0 {
		parts = result.Content
	}
	for _, part := range parts {
		r.again += int(share * float64(contract.EstimateTokens(len(part.Text))))
	}
}
