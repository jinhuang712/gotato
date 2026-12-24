package settingsfile

import (
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/models"
)

// Kept is the last good reading of a file that a person may edit by hand. A
// file in the middle of an edit says nothing, which is not that it states
// nothing, so what it said last stays. The zero Kept has no reading. It is safe
// for concurrent use, and a T is shared by those who read it, so nobody changes
// one.
type Kept[T any] struct {
	mu   sync.Mutex
	last T
	// known says that some reading was good.
	known bool
}

// Reading is what is known of a file at one moment.
type Reading[T any] struct {
	// Value is what the last good reading found, and zero with none.
	Value T
	// Problem is what is wrong with the file as it stands, nil when nothing is.
	Problem error
	// Unknown is why nothing is known of the file: the refusal of what needs
	// it. It is nil once a reading was good.
	Unknown error
}

// Read reads the file with read, and keeps what it finds unless it fails.
//
// [CONCURRENCY] one reading at a time, so what an older one found does not take the place of a newer one's.
func (k *Kept[T]) Read(read func() (T, error)) Reading[T] {
	k.mu.Lock()
	defer k.mu.Unlock()
	value, err := read()
	if err == nil {
		k.last, k.known = value, true
	}
	now := Reading[T]{Value: k.last, Problem: err}
	if !k.known {
		now.Unknown = unknown(err)
	}
	return now
}

// unknown is the refusal of what needs a file that no reading was good of. Its
// text is one part, since a Client may show no more of a refusal than what
// follows its last colon, and the person has to learn which file it is.
func unknown(problem error) error {
	e := models.ErrorOf(ErrInvalid.Code, strings.ReplaceAll(refusal.Text(problem), ": ", ", ")+"; fix it first")
	e.Cause, e.NotRun = ErrInvalid, true
	return e
}
