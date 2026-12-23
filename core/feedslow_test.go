package core

import (
	"context"
	"io"
	"slices"
	"testing"
)

// An Event of the Instance has no number, so nothing can read it again: a
// subscriber that is full, or that fell behind, still gets it, after the stored
// Events that came before it.
func TestASlowSubscriberStillGetsTheUnload(t *testing.T) {
	t.Parallel()
	for name, buffer := range map[string]int{"behind": 1, "full": 5} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			feed := newFeed(nil)
			sub, err := feed.Subscribe(context.Background(), SubscribeBuffer(buffer))
			if err != nil {
				t.Fatal(err)
			}
			for number := uint64(1); number <= 6; number++ {
				feed.publish(storedEvent(number))
			}
			feed.publish(SessionUnloaded{Header: NewHeader("s", "", 0), Why: UnloadWhyClose})
			feed.Close()
			if got := numbers(t, sub, 6); !slices.Equal(got, []uint64{1, 2, 3, 4, 5, 6}) {
				t.Fatalf("stored Events %v, want each once, in order", got)
			}
			if event := next(t, sub); event.Kind() != EventKindSessionUnloaded {
				t.Fatalf("last Event = %s, want %s", event.Kind(), EventKindSessionUnloaded)
			}
			if _, err := sub.Next(context.Background()); err != io.EOF {
				t.Fatalf("Next = %v, want the end", err)
			}
		})
	}
}
