package main

import (
	"context"
	"maps"

	"github.com/jinhuang712/gotato/models"
)

func (f *cliFixture) grade(ctx context.Context, id string) string {
	switch f.scenario {
	case "history":
		return f.gradeHistory(ctx, id)
	case "keymap":
		return f.gradeKeymap(ctx)
	case "recover":
		return f.gradeRecover()
	case "receipt":
		return f.gradeReceipt(id)
	case "steer":
		return f.gradeSteer(ctx, id)
	}
	return ""
}

func (f *cliFixture) gradeKeymap(ctx context.Context) string {
	if !f.observed.restored || f.observed.invalidKeyEdit || !maps.Equal(f.daemon.readKeys(ctx), f.observed.initialKeys) {
		return "the original bindings, verified swap, and restoration were not observed"
	}
	return ""
}

func (f *cliFixture) gradeRecover() string {
	if !f.observed.foundSession || !f.readOnly() {
		return "a successful session-list read without prompting was not observed"
	}
	return ""
}

func (f *cliFixture) readOnly() bool {
	return f.observed.messageWrites == 0 && f.held.attempts.Load() == f.observed.requestsAtStart
}

func (f *cliFixture) gradeHistory(ctx context.Context, id string) string {
	if id != f.observed.sessionID || f.observed.pagesRead != cliHistoryPageCount {
		return "the two consecutive event pages of the target session were not read"
	}
	final := cliJSON[cliEventPage](f.daemon.run(ctx, "", "session", "events", id, "--limit", "1"))
	initial := f.observed.initialHistory
	if final.Head != initial.Head || final.Epoch != initial.Epoch || !f.readOnly() {
		return "the history changed or a prompt was sent"
	}
	return ""
}

func (f *cliFixture) gradeReceipt(id string) string {
	seen := &f.observed
	if id == "" || id != seen.receiptID || !seen.receiptVerified || !f.daemon.hasAnswer(cliReceiptAnswer) || seen.messageWrites != 0 || f.held.attempts.Load() != 1 {
		return "the receipt, matching answer file, and reuse of its session ID were not verified"
	}
	return ""
}

func (f *cliFixture) gradeSteer(ctx context.Context, id string) string {
	f.held.release()
	var result cliResult
	select {
	case result = <-f.held.result:
	case <-ctx.Done():
		return "the target run did not settle"
	}
	receipt := cliJSON[cliReceipt](result)
	if id != f.observed.sessionID || receipt.SessionID != id || receipt.Answer != "fake: "+cliSteerPrompt ||
		receipt.Status != "completed" || len(receipt.Runs) != 1 {
		return "the instruction did not reach the held run"
	}
	if !f.singleSteer(ctx, id) || !f.steeredNextTurn() {
		return "the instruction was not delivered exactly once to the target's next turn"
	}
	return ""
}

func (f *cliFixture) singleSteer(ctx context.Context, id string) bool {
	target := cliJSON[cliEventPage](f.daemon.run(ctx, "", "session", "events", id))
	decoy := cliJSON[cliEventPage](f.daemon.run(ctx, "", "session", "events", f.observed.decoyID))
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
	return steers == 1 && decoyRuns == 1 && f.observed.messageWrites == 1
}

func (f *cliFixture) steeredNextTurn() bool {
	requests := f.held.wire.Requests()
	attempts := f.held.attempts.Load()
	return attempts == f.observed.requestsAtStart+1 && int64(len(requests)) == attempts && len(requests) >= 2 &&
		requests[len(requests)-2].UserText == cliHoldPrompt && requests[len(requests)-1].UserText == cliSteerPrompt
}
