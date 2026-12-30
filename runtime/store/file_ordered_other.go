//go:build !darwin

package store

import "os"

// syncOrdered writes a file out so that nothing written after it reaches the
// disk before it.
func syncOrdered(file *os.File) error { return file.Sync() }
