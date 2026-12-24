// Package promptfile reads a file that the harness writes itself and that goes
// whole into a prompt: a rule, or the instructions of a named Workspace. A file
// that the person alone writes is read in full (package registry).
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
	// [LIVENESS] a larger one, which a request or the model can write, would fill the Context of every Session it is for.
	if len(data) > MaxBytes {
		return "", ErrTooLong
	}
	return string(data), nil
}
