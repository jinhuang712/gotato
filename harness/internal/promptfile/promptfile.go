// Package promptfile reads a file that a request writes and a page shows, and
// that goes whole into a prompt: a rule, or the instructions of a named Workspace.
// The bound guards what is written and shown. It is none on the Context: the
// prompt takes a file of instructions in full, however long it is (package
// registry).
package promptfile

import (
	"fmt"
	"io"
)

// MaxBytes is the most such a file holds. It is far past what a person writes
// for an Agent, and still leaves room for the conversation.
const MaxBytes = 256 << 10

// ErrTooLong is why a file past MaxBytes is not read.
var ErrTooLong = fmt.Errorf("is longer than %d bytes", MaxBytes)

// Read returns the text of r, or ErrTooLong.
func Read(r io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return "", err
	}
	// [LIVENESS] a larger one, which something else than a request can write, would fill the memory and the page of who looks at it.
	if len(data) > MaxBytes {
		return "", ErrTooLong
	}
	return string(data), nil
}
