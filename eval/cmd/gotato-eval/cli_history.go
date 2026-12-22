package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"
)

const (
	cliReleasePoll = 20 * time.Millisecond
	// cliHistorySeedLimit leaves room above the seeded history's length, since
	// a page that stops short of the head never shows the release.
	cliHistorySeedLimit = 200
)

type cliRunner func(ctx context.Context, stdin string, args ...string) cliResult

// seedHistory keeps a conversation of finished runs. It returns the session's
// ID and the events an operator is to page through, as they stand at its final head.
func seedHistory(ctx context.Context, run cliRunner) (string, cliEventPage, error) {
	failed := errors.New("could not seed the kept history")
	id := seedSession(run(ctx, `["first observation","second observation","third observation","fourth observation"]`,
		"--title", "Field notes", "--format", "json", "--prompts", "-"))
	if id == "" {
		return "", cliEventPage{}, failed
	}
	history, err := releasedHistory(ctx, func(ctx context.Context) cliResult {
		return run(ctx, "", "session", "events", id, "--limit", strconv.Itoa(cliHistorySeedLimit))
	})
	if err != nil {
		return "", cliEventPage{}, err
	}
	events := cliHistoryPageSize * cliHistoryPageCount
	history.Events = history.Events[:min(events, len(history.Events))]
	if !history.valid(events) {
		return "", cliEventPage{}, failed
	}
	return id, history, nil
}

// releasedHistory calls read, which returns all the events of a session whose
// runs have ended, until they end with the session's release.
func releasedHistory(ctx context.Context, read func(context.Context) cliResult) (cliEventPage, error) {
	ctx, stop := context.WithTimeout(ctx, cliCommandWait)
	defer stop()
	tick := time.NewTicker(cliReleasePoll)
	defer tick.Stop()
	last := "none finished"
	for {
		res := read(ctx)
		page := cliJSON[cliEventPage](res)
		// [CONCURRENCY] The CLI returns at run_ended, before the daemon stores session_released and moves the head again.
		if page.released() {
			return page, nil
		}
		// A read the context cut short says nothing about the session.
		if ctx.Err() == nil {
			last = describeHistoryRead(res, page)
		}
		select {
		case <-ctx.Done():
			return cliEventPage{}, fmt.Errorf("wait for the seeded session's release: %w (last read: %s)", ctx.Err(), last)
		case <-tick.C:
		}
	}
}

func describeHistoryRead(res cliResult, page cliEventPage) string {
	switch {
	case res.Exit != 0:
		return fmt.Sprintf("exit %d, stderr %q", res.Exit, res.Stderr)
	case page.Epoch == "":
		return "not an event page"
	case len(page.Events) == 0:
		return fmt.Sprintf("head %d, no events", page.Head)
	}
	event := page.Events[len(page.Events)-1]
	return fmt.Sprintf("head %d, last event %d %s", page.Head, event.Number, event.Kind)
}
