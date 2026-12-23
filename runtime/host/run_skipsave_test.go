package host_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// RunResult.Events, the CLI's "events" field, still counts the Events a Run
// produced when it is not saved: those of its own stream.
func TestSkipSaveRunReportsItsEvents(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t)
	ctx := context.Background()
	for _, existing := range []bool{false, true} {
		request := host.RunRequest{Prompt: "hi", SkipSave: true}
		if existing {
			first, err := runner.Run(ctx, host.RunRequest{Prompt: "one"})
			if err != nil {
				t.Fatal(err)
			}
			request.SessionID = first.SessionID
		}
		var streamed []core.Event
		out, err := runner.StreamRun(ctx, request, func(e core.Event) error {
			streamed = append(streamed, e)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		stored := len(storedOnly(streamed))
		if stored == 0 || out.Events != stored {
			t.Fatalf("existing session %v: RunResult.Events = %d, the stream carried %d stored Events", existing, out.Events, stored)
		}
	}
}

// A Run that is not saved leaves no Event in the Record, so its stream does not
// number its Events as Record positions: it numbers them from 1, on its own
// stream, and the next saved Run goes on from the Record's head.
func TestSkipSaveRunDoesNotUseRecordNumbers(t *testing.T) {
	t.Parallel()
	runner, st := newRunner(t)
	ctx := context.Background()
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	before, err := runner.Events(ctx, first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	head := before[len(before)-1].Head().Number

	skipped := streamRun(t, ctx, runner, host.RunRequest{SessionID: first.SessionID, Prompt: "two", SkipSave: true})
	stored := storedOnly(skipped)
	if len(stored) == 0 || stored[0].Head().Number != 1 {
		t.Fatalf("the unsaved Run's first stored Event is numbered %v, want 1: its numbers are not Record positions", numbered(stored))
	}
	if after, err := store.StoredEvents(ctx, st.Records, first.SessionID, head, 0); err != nil || len(after) != 0 {
		t.Fatalf("the unsaved Run wrote %d Events (%v)", len(after), err)
	}

	saved := streamRun(t, ctx, runner, host.RunRequest{SessionID: first.SessionID, Prompt: "three"})
	if got := storedOnly(saved)[0].Head().Number; got != head+1 {
		t.Fatalf("the next saved Run starts at %d, want %d, after the Record's head", got, head+1)
	}
}
