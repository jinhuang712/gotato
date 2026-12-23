package harness

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	// maxPeekBytes is the most a page takes. It stays within the default page of
	// a ReadBack (32 KiB), past which the runtime would keep only the page's
	// start, which is no JSON.
	maxPeekBytes = 30 << 10
	// peekTextBytes is shared by the entries of a page: each text is cut at its
	// share, so fewer entries show more of each.
	peekTextBytes = 24 << 10
	// minPeekTextBytes is the least a text is cut to. A page that is still too
	// long then holds fewer entries, and an entry fewer tool calls.
	minPeekTextBytes = 128
	// peekShrinkPart is the part of each text, one in this many, that a page too
	// long loses at a time. A half would leave a page of many entries with half
	// of what fits.
	peekShrinkPart = 4
)

// peekEntry is an entry with its text whole. bytes is the size of the text the
// Session has, which is more than Text holds for a result that was spilled.
type peekEntry struct {
	contract.PeekEntry

	bytes int
}

// peekCall is where a tool call was made.
type peekCall struct {
	tool     string
	sequence uint64
	number   int
}

// shows reports whether a peer is shown the entry: it says something, or is the
// result of a tool that printed nothing.
func (e peekEntry) shows() bool { return e.Text != "" || len(e.ToolCalls) > 0 || e.Tool != "" }

// peekView is what of a Session's stored Events a peer may read: messages,
// replies, tool results and failed Runs of the conversation as it stands. All
// else, such as reasoning and notices, is left out.
type peekView struct {
	events  []core.Event
	entries []peekEntry
	// calls holds the last call made with each ID, since a provider may use an
	// ID again.
	calls map[models.ToolCallID]peekCall
}

func newPeekView(events []core.Event) *peekView {
	v := &peekView{events: events}
	v.rebuild()
	return v
}

// add takes in the next stored Event. Only a rewind changes what the Events
// before it show, so only a rewind reads them again.
func (v *peekView) add(event core.Event) {
	v.events = append(v.events, event)
	if _, ok := event.(core.SessionRewound); ok {
		v.rebuild()
		return
	}
	v.show(event)
}

func (v *peekView) rebuild() {
	v.entries, v.calls = nil, map[models.ToolCallID]peekCall{}
	for _, event := range currentBranch(v.events) {
		v.show(event)
	}
}

// show adds the entry of event, if it has one.
func (v *peekView) show(event core.Event) {
	var entry peekEntry
	switch e := event.(type) {
	case core.MessageCommitted:
		entry = peekMessage(e.Message)
	case core.ReplyEnded:
		entry = peekReply(e.Message)
		for i, call := range e.Message.ToolCalls {
			v.calls[call.ID] = peekCall{tool: call.ToolID, sequence: e.Number, number: i + 1}
		}
	case core.ReplyCutOff:
		entry = peekReply(e.Message)
		entry.Incomplete = true
	case core.ToolResultCommitted:
		entry = peekResult(e, v.calls[e.CallID])
	case core.RunEnded:
		entry = peekRunError(e)
	}
	if !entry.shows() {
		return
	}
	head := event.Head()
	entry.Sequence, entry.At = head.Number, head.Time.UTC().Truncate(time.Second)
	entry.bytes = max(entry.bytes, len(entry.Text))
	v.entries = append(v.entries, entry)
}

// head is the number of the last Event, shown or not, or 0 for none.
func (v *peekView) head() uint64 {
	if len(v.events) == 0 {
		return 0
	}
	return v.events[len(v.events)-1].Head().Number
}

// last is the sequence of the newest entry, or 0 for none.
func (v *peekView) last() uint64 {
	if len(v.entries) == 0 {
		return 0
	}
	return v.entries[len(v.entries)-1].Sequence
}

// currentBranch returns the events that are part of the conversation as it
// stands. A rewind leaves behind what came after the Event it kept, an earlier
// rewind among them, which then left nothing behind.
func currentBranch(events []core.Event) []core.Event {
	var parts [][]core.Event
	for {
		start, kept := 0, uint64(0)
		for i, event := range slices.Backward(events) {
			if rewound, ok := event.(core.SessionRewound); ok {
				start, kept = i+1, rewound.Kept
				break
			}
		}
		parts = append(parts, events[start:])
		if start == 0 {
			break
		}
		events = events[:start-1]
		if end := slices.IndexFunc(events, func(e core.Event) bool { return e.Head().Number > kept }); end >= 0 {
			events = events[:end]
		}
	}
	slices.Reverse(parts)
	return slices.Concat(parts...)
}

// peekMessage is a message as its sender wrote it, without the frame the
// harness put around it.
func peekMessage(m models.Message) peekEntry {
	if m.Role != models.RoleUser {
		return peekEntry{}
	}
	text, files := contract.SplitAttachments(models.TextOf(m))
	entry := peekEntry{Role: contract.PeekRoleUser}
	if envelope, ok := contract.ParseAgentEnvelope(text); ok {
		text = envelope.Body
		if envelope.Kind != contract.AgentEnvelopeSchedule {
			entry.From, entry.Status = envelope.From, string(envelope.Status)
		}
	}
	if text == "" {
		marks := make([]string, len(files))
		for i, file := range files {
			marks[i] = file.Mark()
		}
		text = strings.Join(marks, " ")
	}
	entry.Text = withImages(text, m.Parts)
	return entry
}

func peekReply(m models.Message) peekEntry {
	entry := peekEntry{Role: contract.PeekRoleAssistant, Text: models.TextOf(m)}
	for _, call := range m.ToolCalls {
		entry.ToolCalls = append(entry.ToolCalls, contract.PeekToolCall{Tool: call.ToolID, Arguments: string(call.Arguments)})
	}
	return entry
}

func peekResult(e core.ToolResultCommitted, call peekCall) peekEntry {
	parts, result := e.Message.Parts, e.Message.ToolResult
	entry := peekEntry{
		Role: contract.PeekRoleToolResult, Status: string(e.Status),
		Tool: cmp.Or(call.tool, "unknown"), CallSequence: call.sequence, CallNumber: call.number,
	}
	text := cmp.Or(resultPartsText(parts), result.SafeError)
	if result.Spilled != nil {
		// The last line names a reference that only the peer can read.
		if start := strings.LastIndex(text, "\n[Result cut: "); start >= 0 {
			text = text[:start]
		}
		entry.bytes = result.Spilled.Bytes
	}
	entry.Text = withImages(text, parts)
	return entry
}

// resultPartsText is what a tool printed, which may be JSON.
func resultPartsText(parts []models.ContentPart) string {
	var texts []string
	for _, part := range parts {
		if part.Kind == models.ContentKindText || part.Kind == models.ContentKindJSON {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// peekRunError is the end of a Run that did not complete, with the text its
// Client is shown.
func peekRunError(e core.RunEnded) peekEntry {
	if e.Status == core.RunStatusCompleted {
		return peekEntry{}
	}
	return peekEntry{
		Role: contract.PeekRoleRunError, Status: string(e.Status), Text: cmp.Or(e.Error, "The run was "+string(e.Status)+"."),
	}
}

// withImages adds to text how many images parts hold, whose bytes are left out.
func withImages(text string, parts []models.ContentPart) string {
	images := 0
	for _, part := range parts {
		if part.Kind == models.ContentKindImage {
			images++
		}
	}
	note := ""
	switch images {
	case 0:
		return text
	case 1:
		note = "[1 image not shown]"
	default:
		note = fmt.Sprintf("[%d images not shown]", images)
	}
	if text == "" {
		return note
	}
	return text + "\n" + note
}

// peekCut is what a page holds of the entries: a range of them, the most bytes
// of each text and the most tool calls of each reply.
type peekCut struct{ from, to, text, calls int }

// shrink takes some of the page away: first text, then the entries furthest
// from the cursor, so that the next page starts with them, and of one entry
// alone its tool calls. It reports false when nothing is left to take.
func (c *peekCut) shrink(forward bool) bool {
	switch {
	case c.text > minPeekTextBytes:
		c.text = max(c.text-c.text/peekShrinkPart, minPeekTextBytes)
	case c.to-c.from > 1 && forward:
		c.to--
	case c.to-c.from > 1:
		c.from++
	case c.calls > 0:
		c.calls /= 2
	default:
		return false
	}
	return true
}

// peekJSON returns the page of entries that args ask for, as JSON of at most
// maxPeekBytes.
func peekJSON(entries []peekEntry, args contract.PeekArgs) (string, error) {
	cut := peekRange(entries, args)
	for _, entry := range entries[cut.from:cut.to] {
		cut.calls = max(cut.calls, len(entry.ToolCalls))
	}
	for {
		encoded, err := encodePage(peekPage(entries, cut, args))
		if err != nil || len(encoded) <= maxPeekBytes || !cut.shrink(args.After != nil) {
			return encoded, err
		}
	}
}

// peekRange is the entries args ask for, whole but for texts over their share
// of the page.
func peekRange(entries []peekEntry, args contract.PeekArgs) peekCut {
	cut := peekCut{to: len(entries)}
	if args.After != nil {
		cut.from = countUpTo(entries, *args.After)
		cut.to = min(cut.from+args.Limit, len(entries))
	} else {
		if args.Before != nil {
			cut.to = countUpTo(entries, *args.Before-1)
		}
		cut.from = max(0, cut.to-args.Limit)
	}
	cut.text = peekTextBytes / max(1, cut.to-cut.from)
	return cut
}

// countUpTo is how many entries have a sequence of at most sequence.
func countUpTo(entries []peekEntry, sequence uint64) int {
	n := 0
	for n < len(entries) && entries[n].Sequence <= sequence {
		n++
	}
	return n
}

// peekPage is what cut leaves of entries, and the cursors on both sides of it.
func peekPage(entries []peekEntry, cut peekCut, args contract.PeekArgs) contract.PeekPage {
	shown := entries[cut.from:cut.to]
	page := contract.PeekPage{
		SessionID: args.SessionID, Entries: make([]contract.PeekEntry, len(shown)),
		HasOlder: cut.from > 0, HasNewer: cut.to < len(entries),
	}
	for i, entry := range shown {
		page.Entries[i] = entry.within(cut)
	}
	switch {
	case len(shown) > 0:
		page.After = shown[len(shown)-1].Sequence
	case args.After != nil:
		page.After = *args.After
	}
	if page.HasOlder {
		page.Before = page.After + 1
		if len(shown) > 0 {
			page.Before = shown[0].Sequence
		}
	}
	return page
}

// within is the entry within bounds. Every string in it that a Session
// or a provider wrote is held to them, so its size is too.
func (e peekEntry) within(bounds peekCut) contract.PeekEntry {
	short := func(text string) string { return cutPeekText(text, len(text), bounds.text) }
	out := e.PeekEntry
	out.From, out.Status, out.Tool = short(e.From), short(e.Status), short(e.Tool)
	out.Text = cutPeekText(e.Text, e.bytes, bounds.text)
	calls := e.ToolCalls[:min(bounds.calls, len(e.ToolCalls))]
	out.ToolCalls, out.ToolCallsOmitted = make([]contract.PeekToolCall, len(calls)), len(e.ToolCalls)-len(calls)
	for i, call := range calls {
		out.ToolCalls[i] = contract.PeekToolCall{Tool: short(call.Tool), Arguments: short(call.Arguments)}
	}
	return out
}

// cutPeekText is the first limit bytes of text, less a character cut in half,
// and how much of the whole size that is when it is not all.
func cutPeekText(text string, size, limit int) string {
	text = cutBytes(text, limit)
	if len(text) >= size {
		return text
	}
	return fmt.Sprintf("%s\n[cut: the first %d of %d bytes]", text, len(text), size)
}

// cutBytes is the first limit bytes of text, less a character cut in half.
func cutBytes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}

func encodePage(page contract.PeekPage) (string, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	// The model reads the page as text, where an escaped < costs six characters.
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(page); err != nil {
		return "", err
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}
