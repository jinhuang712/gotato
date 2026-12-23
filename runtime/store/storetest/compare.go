package storetest

import (
	"fmt"
	"slices"

	"github.com/jinhuang712/gotato/runtime/record"
)

// The rules a failure names, so that an adapter author reads what to fix and
// not only what differed.
const (
	ruleLog        = "Log must return every Entry, facts and log, in order, unchanged"
	ruleLogLimit   = "Log must return at most limit Entries, from the first one after the position, and every Entry when limit is 0 or less"
	ruleLoadFacts  = "Load must return in Loaded.Entries the Entries of Layer fact from the last Checkpoint on, in order, unchanged"
	ruleSegments   = "Load must return the segment_closed Entries from before the last Checkpoint in Loaded.Segments, and Entries from the Checkpoint on stay in Loaded.Entries"
	ruleCheckpoint = "Load must start at the last Checkpoint (Entry.IsCheckpoint) and return its Layer fact Entries only"
	ruleOneRead    = "Load must read the Record in one read: its Entries, its position and its Header all come from the same write"
	ruleFields     = "a store must keep every field of what it was given"
	ruleHeader     = "a store must return every field of the Header of the last write"
	ruleListOrder  = "List must return the last Info of each Record, the most recently updated first (UpdatedAt), ties by ID"
	ruleListPages  = "List must return each Record once across the pages of a walk: a page holds at most Limit Infos, " +
		"Next is the Cursor of the page after it, and the last page names none"
	ruleAtomic = "a refused write must leave the Record as it was, and a write is all or nothing"
)

// failf says that the store broke a rule. A step that failed before the check
// could ask anything is an fmt.Errorf that wraps the store's error. The two are
// told apart so because a broken rule begins with the call that broke it, and an
// error string does not begin with a capital letter, but a method name does.
func failf(format string, args ...any) error { return fmt.Errorf(format, args...) }

// sameEntries compares what a call returned (named by what) with the Entries
// wanted, and names the rule when they are others.
func sameEntries(what string, got, want []record.Entry, rule string) error {
	if !slices.Equal(seqs(got), seqs(want)) {
		return failf("%s returned %v, want %v: %s", what, seqs(got), seqs(want), rule)
	}
	for i := range want {
		if diff := differ(fmt.Sprintf("Entry %d", want[i].Seq), got[i], want[i]); diff != "" {
			return failf("%s returned %s: %s", what, diff, ruleFields)
		}
	}
	return nil
}

// sameLoad compares all of what a Load returned with what it should have, and
// names the rule when its Entries are others.
func sameLoad(what string, got, want record.Loaded, rule string) error {
	if got.Seq != want.Seq {
		return failf("%s returned Seq %d, want %d: Seq is the Seq of the last Entry, log Entries included", what, got.Seq, want.Seq)
	}
	if diff := differ("Header", got.Header, want.Header); diff != "" {
		return failf("%s returned %s: %s", what, diff, ruleHeader)
	}
	if err := sameEntries(what+" (Loaded.Segments)", got.Segments, want.Segments, ruleSegments); err != nil {
		return err
	}
	return sameEntries(what+" (Loaded.Entries)", got.Entries, want.Entries, rule)
}
