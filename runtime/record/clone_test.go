package record

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// A damaged log is refused, and not a panic: a clone copies Entries that a
// store read back.
func TestCloneRefusesAnEntryThatIsNoObject(t *testing.T) {
	t.Parallel()
	for _, data := range []string{`null`, `[]`, `"x"`, `{`} {
		if out, err := dataIn([]byte(data), "copy"); err == nil {
			t.Errorf("dataIn(%s) = %s, want an error", data, out)
		}
	}
}

// A cut between Entries that were written together takes them all.
func TestACutTakesTheWholeStep(t *testing.T) {
	t.Parallel()
	created, closed, ended := core.EventKindSessionCreated, core.EventKindSegmentClosed, core.EventKindCompactionEnded
	turn := core.EventKindTurnStarted
	for name, c := range map[string]struct {
		kinds     []core.EventKind
		at, wants int
	}{
		"a new Session with Segments": {[]core.EventKind{created, closed, closed, turn}, 1, 3},
		"a compaction":                {[]core.EventKind{created, turn, closed, ended, turn}, 3, 4},
		"a compaction that is over":   {[]core.EventKind{created, closed, ended, closed, ended}, 3, 3},
		"an Entry of its own":         {[]core.EventKind{created, turn, closed, ended}, 2, 2},
	} {
		entries := make([]Entry, len(c.kinds))
		for i, kind := range c.kinds {
			entries[i] = Entry{Seq: uint64(i + 1), Kind: kind}
		}
		kept, err := entriesAt(entries, uint64(c.at))
		if err != nil || len(kept) != c.wants {
			t.Errorf("%s: a cut at %d keeps %d Entries (%v), want %d", name, c.at, len(kept), err, c.wants)
		}
	}
}

// A Session that goes back drops its notices and says where it went in one
// step: a cut at any Entry of the step stands at its end, and the history from
// before the step ends in front of it.
func TestACutInARewindTakesTheWholeRewind(t *testing.T) {
	t.Parallel()
	dropped := func(why core.DropWhy) core.Event {
		return core.MessageDropped{MessageID: "n", Source: core.MessageSourceNotice, Why: why}
	}
	var entries []Entry
	for i, event := range []core.Event{
		core.SessionCreated{}, core.TurnStarted{}, dropped(core.DropWhyRunEnded),
		dropped(core.DropWhyRewound), dropped(core.DropWhyRewound), core.SessionRewound{},
		dropped(core.DropWhyRewound), core.SessionRewound{},
	} {
		entry, err := entryOf(withNumber(event, uint64(i+1)), "")
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, entry)
	}
	for at, wants := range map[uint64]int{2: 2, 3: 3, 4: 6, 5: 6, 6: 6, 7: 8} {
		kept, err := entriesAt(entries, at)
		if err != nil || len(kept) != wants {
			t.Errorf("a cut at %d keeps %d Entries (%v), want %d", at, len(kept), err, wants)
		}
	}
}

// An Entry that cannot be read is an error with a code that keeps its cause,
// also when it is the one after the cut.
func TestAnUnreadableEntryKeepsItsCause(t *testing.T) {
	t.Parallel()
	entries := []Entry{{Seq: 1, Kind: core.EventKindReplyCutOff}, {Seq: 2, Kind: core.EventKindNoticeCommitted, Data: json.RawMessage(`{`)}}
	_, err := entriesAt(entries, 1)
	if _, ok := errors.AsType[*json.SyntaxError](err); !ok || !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("a cut before a damaged Entry = %v, want invalid_argument with the cause", err)
	}
}
