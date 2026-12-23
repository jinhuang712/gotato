package text

import (
	"crypto/rand"
	"encoding/hex"
)

// NewID returns a random, restart-safe identifier: 32 hex digits. A Record
// takes it as its ID, a Store names a removed Record's tomb with it, and an
// Instance its name.
func NewID() string {
	var buf [16]byte
	// Read fills buf and never fails: without random bytes it ends the program.
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}
