package record

import "github.com/jinhuang712/gotato/core"

// A Record writes some Entries in one step, and a reader that stops between
// them would see a Session that never was. The steps of more than one Entry
// are:
//   - session_created with the Segments it lists;
//   - closed Segments with the compaction_ended that uses them;
//   - a Cut-off reply with the notice that tells the Model of it;
//   - the notices that a rewind drops with its session_rewound.

// sameStep reports whether next, the Entry after entry, was written in the same
// step.
func sameStep(entry, next Entry) (bool, error) {
	switch entry.Kind {
	case core.EventKindSessionCreated:
		return next.Kind == core.EventKindSegmentClosed, nil
	case core.EventKindSegmentClosed:
		return next.Kind == core.EventKindSegmentClosed || next.Kind == core.EventKindCompactionEnded, nil
	case core.EventKindReplyCutOff:
		return tellsOfCutOff(next, entry.Seq)
	case core.EventKindMessageDropped:
		if back, err := goesBack(entry); !back || err != nil {
			return false, err
		}
		return goesBack(next)
	}
	return false, nil
}

// goesBack reports whether entry is of the step in which a Session goes back.
func goesBack(entry Entry) (bool, error) {
	if entry.Kind != core.EventKindMessageDropped {
		return entry.Kind == core.EventKindSessionRewound, nil
	}
	event, err := entry.Event("")
	dropped, ok := event.(core.MessageDropped)
	return ok && dropped.Why == core.DropWhyRewound, err
}

// tellsOfCutOff reports whether entry commits the notice that the reply of the
// Entry numbered reply was cut off.
func tellsOfCutOff(entry Entry, reply uint64) (bool, error) {
	event, err := entry.Event("")
	if err != nil {
		return false, err
	}
	committed, ok := event.(core.NoticeCommitted)
	if !ok || committed.Message.Notice == nil {
		return false, nil
	}
	notice := committed.Message.Notice
	return notice.Kind == core.NoticeReplyCutOff && notice.CausedBy == reply, nil
}
