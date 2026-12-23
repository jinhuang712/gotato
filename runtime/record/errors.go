package record

import (
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

// codeInterrupted is the cause of a Run, of a reply or of a Tool call that ended
// because the Instance that ran it stopped. Stored logs hold it.
const codeInterrupted models.ErrorCode = "interrupted"

var (
	// ErrNotFound is what a read of a Record's log returns for an unknown or
	// deleted Record ID, and what a store returns for the same, and for an
	// Append to a Record that was deleted and created again.
	ErrNotFound = models.ErrorOf(models.CodeNotFound, "record: not found")
)

// errorf is models.ErrorOf with a message written as fmt.Sprintf writes it.
func errorf(code models.ErrorCode, format string, args ...any) *models.RuntimeError {
	return models.ErrorOf(code, fmt.Sprintf(format, args...))
}

// badEntry says that a stored Entry cannot be read, and keeps why.
func badEntry(entry Entry, cause error) error {
	err := errorf(models.CodeInvalidArgument, "record: entry %d (%s): %v", entry.Seq, entry.Kind, cause)
	err.Cause = cause
	return err
}

// errEntriesRemoved says that a store pruned the part of a log a call asks for.
func errEntriesRemoved() error {
	return models.ErrorOf(models.CodeInvalidState, "record: the Entries that hold this part of the Session were removed")
}
