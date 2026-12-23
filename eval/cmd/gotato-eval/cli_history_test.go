package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

func historyResult(t *testing.T, head uint64, events ...cliEvent) cliResult {
	t.Helper()
	raw, err := json.Marshal(cliEventPage{Epoch: "the-epoch", Head: head, Events: events})
	if err != nil {
		t.Fatal(err)
	}
	return cliResult{Stdout: string(raw)}
}

func TestCLIHistoryBaselineWaitsForTheRelease(t *testing.T) {
	first, ended := cliEvent{Number: 1, Kind: "session_released"}, cliEvent{Number: 2, Kind: "run_ended"}
	reads := []cliResult{
		historyResult(t, 2, first, ended),
		{Exit: 1},
		historyResult(t, 3, first),
		historyResult(t, 3, first, ended, cliEvent{Number: 3, Kind: "session_released"}),
	}
	synctest.Test(t, func(t *testing.T) {
		n := 0
		got, err := releasedHistory(t.Context(), func(context.Context) cliResult {
			n++
			return reads[min(n, len(reads))-1]
		})
		if err != nil || got.Head != 3 || n != len(reads) {
			t.Fatalf("took head %d after %d reads: %v", got.Head, n, err)
		}
	})
}

func TestCLIHistoryWaitReportsWhyItStopped(t *testing.T) {
	ended := historyResult(t, 7, cliEvent{Number: 7, Kind: "run_ended"})
	for _, tc := range []struct {
		name     string
		read     cliResult
		cancelAt int
		cause    error
		want     string
	}{
		{name: "never released", read: ended, cause: context.DeadlineExceeded, want: "head 7, last event 7 run_ended"},
		{name: "broken command", read: cliResult{Exit: 2, Stderr: "unknown flag"}, cause: context.DeadlineExceeded, want: `exit 2, stderr "unknown flag"`},
		{name: "unreadable output", read: cliResult{Stdout: "{"}, cause: context.DeadlineExceeded, want: "not an event page"},
		{name: "canceled later", read: ended, cancelAt: 2, cause: context.Canceled, want: "head 7, last event 7 run_ended"},
		{name: "canceled at once", read: ended, cancelAt: 1, cause: context.Canceled, want: "none finished"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				n := 0
				_, err := releasedHistory(ctx, func(context.Context) cliResult {
					n++
					if n == tc.cancelAt {
						cancel()
						return cliResult{Exit: 1, Stderr: "killed"}
					}
					return tc.read
				})
				if !errors.Is(err, tc.cause) || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("got %v, want %v with %q", err, tc.cause, tc.want)
				}
			})
		})
	}
}

func TestCLIHistorySeedReadsPastTheDefaultLimit(t *testing.T) {
	var events []cliEvent
	for n := uint64(1); n <= cliHistorySeedLimit; n++ {
		events = append(events, cliEvent{Number: n, Kind: "session_released"})
	}
	var argv []string
	id, history, err := seedHistory(t.Context(), func(_ context.Context, stdin string, args ...string) cliResult {
		if stdin != "" {
			return cliResult{Stdout: `{"session_id":"case-id","status":"completed"}`}
		}
		argv = args
		return historyResult(t, cliHistorySeedLimit, events...)
	})
	if err != nil || id != "case-id" || history.Head != cliHistorySeedLimit || !history.valid(cliHistoryPageSize*cliHistoryPageCount) {
		t.Fatalf("seeded %q at head %d with %d events: %v", id, history.Head, len(history.Events), err)
	}
	if !slices.Equal(argv, []string{"session", "events", "case-id", "--limit", "200"}) {
		t.Fatalf("read the history with %q", argv)
	}
}
