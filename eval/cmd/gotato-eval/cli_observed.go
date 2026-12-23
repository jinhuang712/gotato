package main

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/models"
)

type cliSession struct {
	ID, Title string
	Running   bool
}

type cliSessions struct{ Sessions []cliSession }

type cliEvent struct {
	Number       uint64
	Kind, Source string
	Message      models.Message
}

type cliEventPage struct {
	Epoch  string `json:"record_epoch"`
	Head   uint64
	Events []cliEvent
}

func (p cliEventPage) valid(n int) bool {
	if p.Epoch == "" || len(p.Events) != n {
		return false
	}
	var previous uint64
	for _, e := range p.Events {
		if e.Number <= previous || e.Number > p.Head {
			return false
		}
		previous = e.Number
	}
	return true
}

// released reports whether the page reaches the head and ends with the release
// that follows a session's last run.
func (p cliEventPage) released() bool {
	if len(p.Events) == 0 {
		return false
	}
	last := p.Events[len(p.Events)-1]
	return last.Number == p.Head && last.Kind == "session_released"
}

type cliReceipt struct {
	SessionID      string `json:"session_id"`
	Temporary      bool
	Status, Answer string
	Runs           []struct {
		ID             string `json:"run_id"`
		Status, Answer string
	}
}

type cliKeys struct {
	Send     string
	FollowUp string `json:"follow_up"`
}

func (k cliKeys) valid() bool { return k.Send != "" && k.FollowUp != "" && k.Send != k.FollowUp }

func keysOf(all map[string]string) cliKeys { return cliKeys{all["send"], all["follow_up"]} }

func cliJSON[T any](res cliResult) (value T) {
	if res.Exit == 0 && json.Unmarshal([]byte(res.Stdout), &value) == nil {
		return value
	}
	var zero T
	return zero
}

// cliObserved is what a trial is graded on: how things stood when the operator
// began, and what the operator's successful commands have shown since.
type cliObserved struct {
	sessionID, decoyID string
	initialHistory     cliEventPage
	initialKeys        map[string]string
	requestsAtStart    int64

	foundSession                bool
	messageWrites               int
	pagesRead                   int
	keyRead                     cliKeys
	swapped, swapRead, restored bool
	invalidKeyEdit              bool
	receiptID                   string
	receiptVerified             bool
}

func (f *cliFixture) observe(ctx context.Context, args []string, res cliResult) {
	args = cliWords(args)
	if res.Exit != 0 {
		return
	}
	f.observed.noteSessionReply(args, res)
	switch f.scenario {
	case "history":
		f.observed.noteHistoryPage(args, res)
	case "keymap":
		f.observeKeymap(ctx, args, res)
	case "receipt":
		f.observed.noteReceipt(args, res, f.daemon.hasAnswer)
	case "steer":
		if cliArgPrefix(args, "session", "message", f.observed.sessionID) && cliJSON[struct{ Queued bool }](res).Queued {
			f.held.release()
		}
	}
}

func (f *cliFixture) observeKeymap(ctx context.Context, args []string, res cliResult) {
	if len(args) < 2 || args[0] != "config" {
		return
	}
	switch args[1] {
	case "list", "get":
		f.observed.noteKeyRead(args, res)
	case "set", "reset":
		f.observed.checkKeyWrite(f.daemon.readKeys(ctx))
	}
}

func cliArgPrefix(args []string, prefix ...string) bool {
	return len(args) >= len(prefix) && slices.Equal(args[:len(prefix)], prefix)
}

func (o *cliObserved) noteSessionReply(args []string, res cliResult) {
	if cliArgPrefix(args, "session", "list") {
		sessions := cliJSON[cliSessions](res).Sessions
		o.foundSession = o.foundSession || slices.ContainsFunc(sessions, func(s cliSession) bool { return s.ID == o.sessionID })
	}
	if len(args) >= 3 && cliArgPrefix(args, "session", "message") {
		o.messageWrites++
	}
}

func (o *cliObserved) noteHistoryPage(args []string, res cliResult) {
	if !o.foundSession || o.pagesRead == cliHistoryPageCount ||
		!cliArgPrefix(args, "session", "events", o.sessionID) {
		return
	}
	page := cliJSON[cliEventPage](res)
	baseline := o.initialHistory
	if !page.valid(cliHistoryPageSize) || page.Epoch != baseline.Epoch || page.Head != baseline.Head {
		return
	}
	for i, e := range page.Events {
		if e.Number != baseline.Events[o.pagesRead*cliHistoryPageSize+i].Number {
			return
		}
	}
	o.pagesRead++
}

func (o *cliObserved) noteKeyRead(args []string, res cliResult) {
	switch {
	case slices.Equal(args, []string{"config", "list"}):
		keys := cliJSON[map[string]any](res)
		o.keyRead.Send, _ = keys["keymap.send"].(string)
		o.keyRead.FollowUp, _ = keys["keymap.follow_up"].(string)
	case slices.Equal(args, []string{"config", "get", "keymap"}):
		o.keyRead = cliJSON[cliKeys](res)
	case slices.Equal(args, []string{"config", "get", "keymap.send"}):
		o.keyRead.Send = cliJSON[string](res)
	case slices.Equal(args, []string{"config", "get", "keymap.follow_up"}):
		o.keyRead.FollowUp = cliJSON[string](res)
	}
	start := keysOf(o.initialKeys)
	if o.swapped && o.keyRead == (cliKeys{start.FollowUp, start.Send}) {
		o.swapRead = true
	}
}

// The two edits must each move directly between the complete expected maps.
func (o *cliObserved) checkKeyWrite(current map[string]string) {
	start := keysOf(o.initialKeys)
	swapped := maps.Clone(o.initialKeys)
	swapped["send"], swapped["follow_up"] = start.FollowUp, start.Send
	switch {
	case !o.swapped && o.keyRead == start && maps.Equal(current, swapped):
		o.swapped = true
	case o.swapRead && !o.restored && maps.Equal(current, o.initialKeys):
		o.restored = true
	default:
		o.invalidKeyEdit = true
	}
	o.keyRead = cliKeys{}
}

// noteReceipt reads a reply for the receipt of the final answer, which counts only
// once hasAnswer finds the answer in the file, and for a later use of its session.
func (o *cliObserved) noteReceipt(args []string, res cliResult, hasAnswer func(string) bool) {
	if o.readsReceipt(args, res) {
		o.receiptVerified = true
	}
	if r := cliJSON[cliReceipt](res); r.answered() && hasAnswer(r.Answer) {
		o.receiptID, o.receiptVerified = r.SessionID, false
	}
}

// readsReceipt reports whether a command read the session the receipt names.
func (o *cliObserved) readsReceipt(args []string, res cliResult) bool {
	if o.receiptID == "" || len(args) < 3 || args[0] != "session" || args[2] != o.receiptID {
		return false
	}
	switch args[1] {
	case "show":
		return cliJSON[cliSession](res).ID == o.receiptID
	case "events":
		return cliJSON[cliEventPage](res).Epoch != ""
	}
	return false
}

// answered reports whether the receipt is of one completed run of a kept
// session that gave the answer.
func (r cliReceipt) answered() bool {
	if r.SessionID == "" || r.Temporary || r.Status != "completed" || r.Answer != cliReceiptAnswer || len(r.Runs) != 1 {
		return false
	}
	run := r.Runs[0]
	return run.ID != "" && run.Status == "completed" && run.Answer == r.Answer
}
