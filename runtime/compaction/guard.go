package compaction

import (
	"fmt"
	"reflect"
	"runtime/debug"
)

// This file calls the parts and the store a team supplies, so that a faulty one
// drops a compaction and never the Run.

// guardPanic runs call, and turns a panic in it into an error of ErrBadPart.
// [LIVENESS] a panicking part would end the process or leave a compaction_started with no ending, instead of dropping the compaction.
func guardPanic(name string, call func()) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("%w: %s panicked: %v\n%s", ErrBadPart, name, recovered, debug.Stack())
		}
	}()
	call()
	return nil
}

// callPart calls a part. A panic, and an error it returns, are ErrBadPart: the
// error says which part, and its own text stays in the chain.
func callPart[R any](name string, call func() (R, error)) (result R, err error) {
	if perr := guardPanic(name, func() { result, err = call() }); perr != nil {
		var zero R
		return zero, perr
	}
	if err != nil {
		var zero R
		return zero, fmt.Errorf("%w: %s failed: %w", ErrBadPart, name, err)
	}
	return result, nil
}

// callStore makes a store write. A panic is ErrBadPart; the store's own error
// is returned as it is, since its code (store_failure, conflict) is the
// caller's to read.
func callStore(name string, write func() error) error {
	var err error
	if panicked := guardPanic(name, func() { err = write() }); panicked != nil {
		return panicked
	}
	return err
}

// isNilStore reports whether store is nil or holds a nil pointer.
// [LIVENESS] a caller that wraps a nil *record.Record would panic in the middle of a Run.
func isNilStore(store SegmentStore) bool {
	if store == nil {
		return true
	}
	v := reflect.ValueOf(store)
	return v.Kind() == reflect.Pointer && v.IsNil()
}
