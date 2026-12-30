package record

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// queuedSource is a stored Record of a Run that goes, for a test to add to.
func queuedSource(t *testing.T) *Record {
	t.Helper()
	s := New(WithID("source"))
	startWriting(s, "instance-a", nil)
	put(t, s, core.RunStarted{Header: core.NewHeader("", "run-1", 0)})
	commitUser(t, s, "prompt")
	return s
}

// put writes events as a live Session does.
func put(t *testing.T, s *Record, events ...core.Event) {
	t.Helper()
	if _, err := s.Write(t.Context(), events); err != nil {
		t.Fatal(err)
	}
}

func userMessage(id string) models.Message {
	message := models.UserMessage("text of " + id)
	message.ID = models.MessageID(id)
	return message
}

// commitUser puts a user Message in the Context and writes its Event.
func commitUser(t *testing.T, s *Record, id string) {
	t.Helper()
	if err := s.Append(userMessage(id)); err != nil {
		t.Fatal(err)
	}
	put(t, s, core.MessageCommitted{Header: core.NewHeader("", "run-1", 1), Message: userMessage(id), Source: core.MessageSourceSteer})
}

// queueUser writes that a user Message waits.
func queueUser(t *testing.T, s *Record, id string) {
	t.Helper()
	put(t, s, core.MessageQueued{Header: core.NewHeader("", "run-1", 1), Message: userMessage(id), Source: core.MessageSourceSteer})
}

// taken returns what s has queued for its store, and marks it stored.
func taken(t *testing.T, s *Record) []Entry {
	t.Helper()
	entries, _, _, err := takeEntries(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > 0 {
		stored(s, entries[len(entries)-1].Seq)
	}
	return entries
}

// droppedIn are the messages that entries drop, each with why, in order.
func droppedIn(t *testing.T, entries []Entry) []string {
	t.Helper()
	var out []string
	for _, entry := range entries {
		event, err := entry.Event("")
		if err != nil {
			t.Fatal(err)
		}
		if dropped, ok := event.(core.MessageDropped); ok {
			out = append(out, string(dropped.MessageID)+" "+string(dropped.Why)+" "+string(dropped.RunID))
		}
	}
	return out
}

// loadedFrom is the Record that a load of a log gives: it starts at the last
// Checkpoint.
func loadedFrom(t *testing.T, log []Entry) *Record {
	t.Helper()
	rec, err := recordAt(log, uint64(len(log)))
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// withoutQueued is log as an earlier version wrote it: its Checkpoints do not
// say which messages wait.
func withoutQueued(t *testing.T, log []Entry) []Entry {
	t.Helper()
	out := slices.Clone(log)
	for i, entry := range out {
		if !entry.IsCheckpoint() {
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(entry.Data, &fields); err != nil {
			t.Fatal(err)
		}
		delete(fields, "queued")
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		out[i].Data = data
	}
	return out
}

// A clone copies the whole log up to its cut, and drops each message that waited
// there once, as forked: a Checkpoint before the cut that names it too adds no
// second drop, and one of an earlier version hides none. The copy then has
// nothing left to drop, also when it is loaded from its last Checkpoint.
func TestAClonedCutDropsWhatWaitedThereOnce(t *testing.T) {
	t.Parallel()
	source := queuedSource(t)
	queueUser(t, source, "m1")
	source.Checkpoint(core.CompactionWhyPastCeiling, nil, nil)
	queueUser(t, source, "m2")
	source.Checkpoint(core.CompactionWhyPastCeiling, nil, nil)
	commitUser(t, source, "m1")
	log := taken(t, source)

	const m1, m2 = "m1 forked run-1", "m2 forked run-1"
	// session_created, session_claimed, run_started and the prompt come first.
	want := [][]string{nil, nil, nil, nil, {m1}, {m1}, {m1, m2}, {m1, m2}, {m2}}
	if len(log) != len(want) {
		t.Fatalf("the source holds %d Entries, want %d", len(log), len(want))
	}
	for version, log := range map[string][]Entry{"this version": log, "an earlier version": withoutQueued(t, log)} {
		for i, drops := range want {
			at := i + 1
			copied, err := cloneAt(log[:at], "copy", nil)
			if err != nil {
				t.Fatal(err)
			}
			startWriting(copied, "instance-b", nil)
			entries := taken(t, copied)
			if got := droppedIn(t, entries[at:]); !slices.Equal(got, drops) {
				t.Errorf("%s: a clone at Entry %d drops %q, want %q", version, at, got, drops)
			}
			again := loadedFrom(t, entries)
			takeOver(again, "instance-c", core.ClaimWhyWriterGone, nil)
			if got := droppedIn(t, taken(t, again)); len(got) != 0 {
				t.Errorf("%s: a takeover of the clone at Entry %d drops %q again", version, at, got)
			}
		}
	}
}

// A message can wait between two Runs while the Session goes back. It waits
// after that too, so the session_rewound, where a load starts, names it.
func TestARewindKeepsTheMessagesThatWait(t *testing.T) {
	t.Parallel()
	source := queuedSource(t)
	queueUser(t, source, "m1")
	put(t, source, core.RunEnded{Header: core.NewHeader("", "run-1", 0), Status: core.RunStatusCompleted})
	log := taken(t, source)
	if _, err := rewind(source, log, hostlink.RewindPoint{MessageID: "prompt"}, nil); err != nil {
		t.Fatal(err)
	}
	log = append(log, taken(t, source)...)

	next := loadedFrom(t, log)
	takeOver(next, "instance-b", core.ClaimWhyWriterGone, nil)
	if got, want := droppedIn(t, taken(t, next)), []string{"m1 writer_gone run-1"}; !slices.Equal(got, want) {
		t.Errorf("the takeover dropped %q, want %q", got, want)
	}
}

// A Record that its writer released stays in memory, and is claimed again there.
// Each claim drops the messages that no inbox holds any more, once, and leaves
// those that one does to a later claim, also after a claim that was given up
// before it wrote.
func TestAClaimOfAWarmCopyDropsWhatNoInboxHolds(t *testing.T) {
	t.Parallel()
	source := queuedSource(t)
	queueUser(t, source, "m1")
	queueUser(t, source, "m2")
	put(t, source, core.RunEnded{Header: core.NewHeader("", "run-1", 0), Status: core.RunStatusCompleted})
	release(source)
	log := taken(t, source)

	if got := stillWaiting(source, []models.MessageID{"m1", "m2", "gone"}); !slices.Equal(got, []models.MessageID{"m1", "m2"}) {
		t.Fatalf("%q wait, want m1 and m2", got)
	}
	for _, step := range []struct {
		held  []models.MessageID
		drops []string
	}{
		{[]models.MessageID{"m1", "m2"}, nil},
		{[]models.MessageID{"m2"}, []string{"m1 writer_gone run-1"}},
		{nil, []string{"m2 writer_gone run-1"}},
		{nil, nil},
	} {
		stillWaiting(source, step.held)
		takeOver(source, "instance-a", core.ClaimWhyIdle, nil)
		source.Checkpoint(core.CompactionWhyPastCeiling, nil, nil)
		release(source)
		entries := taken(t, source)
		if got := droppedIn(t, entries); !slices.Equal(got, step.drops) {
			t.Errorf("while an inbox holds %q the claim drops %q, want %q", step.held, got, step.drops)
		}
		log = append(log, entries...)
		var waits []models.MessageID
		for _, pending := range loadedFrom(t, log).queued {
			waits = append(waits, pending.MessageID)
		}
		if !slices.Equal(waits, step.held) {
			t.Errorf("a load from the Checkpoint says that %q wait, want %q", waits, step.held)
		}
	}
}
