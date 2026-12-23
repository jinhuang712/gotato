package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

const (
	mebibyte = 1 << 20
	// maxInputBytes is the most that the Daemon takes in one request, so more
	// could not be sent.
	maxInputBytes = mebibyte
)

// readInput reads what an operation takes from standard input.
func readInput(stdin io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(stdin, maxInputBytes+1))
	// [SECURITY] stdin can contain secrets, so underlying read errors stay private.
	if err != nil {
		return nil, errors.New("could not read configuration from stdin")
	}
	// [LIVENESS] limit the amount buffered from a piped input.
	if len(data) > maxInputBytes {
		return nil, usagef("stdin exceeds %d MiB", maxInputBytes/mebibyte)
	}
	return data, nil
}

// readJSON reads one JSON object from standard input.
func readJSON[T any](stdin io.Reader) (T, error) {
	var zero T
	data, err := readInput(stdin)
	if err != nil {
		return zero, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var value *T
	// [SECURITY] the decoder can quote unknown field names, so use a fixed error.
	if err := decoder.Decode(&value); err != nil || value == nil || decoder.Decode(new(any)) != io.EOF {
		return zero, usagef("expected one JSON object with recognized fields on stdin")
	}
	return *value, nil
}
