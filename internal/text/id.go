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
	if _, err := rand.Read(buf[:]); err != nil {
		panic("record: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(buf[:])
}
