package record

import (
	"github.com/jinhuang712/gotato/models"
)

// codeInterrupted is the cause of a Run, or of a reply, that ended because the
// Instance that ran it stopped. Stored logs hold it.
const codeInterrupted models.ErrorCode = "interrupted"

var (
	// ErrNotFound is what a read of a Record's log returns for an unknown or
	// deleted Record ID, and what a store returns for the same, and for an
	// Append to a Record that was deleted and created again.
	ErrNotFound = models.ErrorOf(models.CodeNotFound, "record: not found")
)
