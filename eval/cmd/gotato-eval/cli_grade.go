package main

import (
	"context"
	"maps"
	"os"
	"path/filepath"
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

func (f *cliFixture) readKeys(ctx context.Context) map[string]string {
	return cliJSON[map[string]string](f.run(ctx, "", "config", "get", "keymap"))
}

func (f *cliFixture) observe(ctx context.Context, args []string, res cliResult) {
	args = cliWords(args)
	if res.Exit != 0 {
		return
	}
	f.observeSessionReply(args, res)
	switch f.scenario {
	case "history":
		f.observeHistory(args, res)
	case "keymap":
		f.observeKeymap(ctx, args, res)
	case "receipt":
		f.observeReceipt(args, res)
	case "steer":
		if cliArgPrefix(args, "session", "message", f.sessionID) && cliJSON[struct{ Queued bool }](res).Queued {
			f.release()
		}
	}
}

func cliArgPrefix(args []string, prefix ...string) bool {
	return len(args) >= len(prefix) && slices.Equal(args[:len(prefix)], prefix)
}

func (f *cliFixture) observeSessionReply(args []string, res cliResult) {
	if cliArgPrefix(args, "session", "list") {
		sessions := cliJSON[cliSessions](res).Sessions
		f.foundSession = f.foundSession || slices.ContainsFunc(sessions, func(s cliSession) bool { return s.ID == f.sessionID })
	}
	if len(args) >= 3 && cliArgPrefix(args, "session", "message") {
		f.messageWrites++
	}
}

func (f *cliFixture) observeHistory(args []string, res cliResult) {
	if !f.foundSession || f.pagesRead == cliHistoryPageCount ||
		!cliArgPrefix(args, "session", "events", f.sessionID) {
		return
	}
	page := cliJSON[cliEventPage](res)
	baseline := f.initialHistory
	if !page.valid(cliHistoryPageSize) || page.Epoch != baseline.Epoch || page.Head != baseline.Head {
		return
	}
	for i, e := range page.Events {
		if e.Number != baseline.Events[f.pagesRead*cliHistoryPageSize+i].Number {
			return
		}
	}
	f.pagesRead++
}

func (f *cliFixture) observeKeymap(ctx context.Context, args []string, res cliResult) {
	if len(args) < 2 || args[0] != "config" {
		return
	}
	start := keysOf(f.initialKeys)
	swapped := cliKeys{start.FollowUp, start.Send}
	switch args[1] {
	case "list", "get":
		f.observeKeyRead(args, res)
		if f.swapped && f.keyRead == swapped {
			f.swapRead = true
		}
	case "set", "reset":
		f.checkKeyWrite(f.readKeys(ctx))
	}
}

// The two edits must each move directly between the complete expected maps.
func (f *cliFixture) checkKeyWrite(current map[string]string) {
	start := keysOf(f.initialKeys)
	swapped := maps.Clone(f.initialKeys)
	swapped["send"], swapped["follow_up"] = start.FollowUp, start.Send
	switch {
	case !f.swapped && f.keyRead == start && maps.Equal(current, swapped):
		f.swapped = true
	case f.swapRead && !f.restored && maps.Equal(current, f.initialKeys):
		f.restored = true
	default:
		f.invalidKeyEdit = true
	}
	f.keyRead = cliKeys{}
}

func (f *cliFixture) observeKeyRead(args []string, res cliResult) {
	switch {
	case slices.Equal(args, []string{"config", "list"}):
		keys := cliJSON[map[string]any](res)
		f.keyRead.Send, _ = keys["keymap.send"].(string)
		f.keyRead.FollowUp, _ = keys["keymap.follow_up"].(string)
	case slices.Equal(args, []string{"config", "get", "keymap"}):
		f.keyRead = cliJSON[cliKeys](res)
	case slices.Equal(args, []string{"config", "get", "keymap.send"}):
		f.keyRead.Send = cliJSON[string](res)
	case slices.Equal(args, []string{"config", "get", "keymap.follow_up"}):
		f.keyRead.FollowUp = cliJSON[string](res)
	}
}

func (f *cliFixture) observeReceipt(args []string, res cliResult) {
	if len(args) >= 3 && f.receiptID != "" && args[0] == "session" && args[2] == f.receiptID {
		if args[1] == "show" && cliJSON[cliSession](res).ID == f.receiptID ||
			args[1] == "events" && cliJSON[cliEventPage](res).Epoch != "" {
			f.receiptVerified = true
		}
	}
	r := cliJSON[cliReceipt](res)
	if r.SessionID == "" || r.Temporary || r.Status != "completed" || r.Answer != cliReceiptAnswer ||
		len(r.Runs) != 1 || r.Runs[0].ID == "" || r.Runs[0].Status != "completed" || r.Runs[0].Answer != r.Answer {
		return
	}
	if !f.hasReceiptAnswer(r.Answer) {
		return
	}
	f.receiptID, f.receiptVerified = r.SessionID, false
}

func (f *cliFixture) hasReceiptAnswer(answer string) bool {
	data, err := os.ReadFile(filepath.Join(f.workspace, "answer.txt"))
	return err == nil && string(data) == answer
}

func (f *cliFixture) grade(ctx context.Context, id string) string {
	switch f.scenario {
	case "history":
		return f.gradeHistory(ctx, id)
	case "keymap":
		if !f.restored || f.invalidKeyEdit || !maps.Equal(f.readKeys(ctx), f.initialKeys) {
			return "the original bindings, verified swap, and restoration were not observed"
		}
	case "recover":
		if !f.foundSession || !f.readOnly() {
			return "a successful session-list read without prompting was not observed"
		}
	case "receipt":
		return f.gradeReceipt(id)
	case "steer":
		return f.gradeSteer(ctx, id)
	}
	return ""
}

func (f *cliFixture) readOnly() bool {
	return f.messageWrites == 0 && f.attempts.Load() == f.requestsAtStart
}

func (f *cliFixture) gradeHistory(ctx context.Context, id string) string {
	if id != f.sessionID || f.pagesRead != cliHistoryPageCount {
		return "the two consecutive event pages of the target session were not read"
	}
	final := cliJSON[cliEventPage](f.run(ctx, "", "session", "events", id, "--limit", "1"))
	if final.Head != f.initialHistory.Head || final.Epoch != f.initialHistory.Epoch || !f.readOnly() {
		return "the history changed or a prompt was sent"
	}
	return ""
}

func (f *cliFixture) gradeReceipt(id string) string {
	if id == "" || id != f.receiptID || !f.receiptVerified || !f.hasReceiptAnswer(cliReceiptAnswer) || f.messageWrites != 0 || f.attempts.Load() != 1 {
		return "the receipt, matching answer file, and reuse of its session ID were not verified"
	}
	return ""
}

func (f *cliFixture) gradeSteer(ctx context.Context, id string) string {
	f.release()
	var result cliResult
	select {
	case result = <-f.heldRun:
	case <-ctx.Done():
		return "the target run did not settle"
	}
	receipt := cliJSON[cliReceipt](result)
	if id != f.sessionID || receipt.SessionID != id || receipt.Answer != "fake: "+cliSteerPrompt ||
		receipt.Status != "completed" || len(receipt.Runs) != 1 {
		return "the instruction did not reach the held run"
	}
	if !f.singleSteer(ctx, id) || !f.steeredNextTurn() {
		return "the instruction was not delivered exactly once to the target's next turn"
	}
	return ""
}

func (f *cliFixture) singleSteer(ctx context.Context, id string) bool {
	target := cliJSON[cliEventPage](f.run(ctx, "", "session", "events", id))
	decoy := cliJSON[cliEventPage](f.run(ctx, "", "session", "events", f.decoyID))
	steers, decoyRuns := 0, 0
	for _, e := range target.Events {
		if e.Kind == "message_committed" && e.Source == "steer" && models.TextOf(e.Message) == cliSteerPrompt {
			steers++
		}
	}
	for _, e := range decoy.Events {
		if e.Kind == "run_started" {
			decoyRuns++
		}
	}
	return steers == 1 && decoyRuns == 1 && f.messageWrites == 1
}

func (f *cliFixture) steeredNextTurn() bool {
	requests := f.wire.Requests()
	attempts := f.attempts.Load()
	return attempts == f.requestsAtStart+1 && int64(len(requests)) == attempts && len(requests) >= 2 &&
		requests[len(requests)-2].UserText == cliHoldPrompt && requests[len(requests)-1].UserText == cliSteerPrompt
}
