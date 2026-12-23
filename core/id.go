package core

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"sync/atomic"
)

// nextID returns "<prefix>-<8 hex process nonce>-<counter hex>". The nonce is
// drawn once per process, so IDs stay unique across restarts and across
// processes that share one Session store, and the counter keeps them cheap and
// tells them apart within a process.
func nextID(prefix string) string {
	return prefix + "-" + processNonce + "-" + strconv.FormatUint(globalID.Add(1), 16)
}

var globalID atomic.Uint64

var processNonce = func() string {
	var buf [4]byte
	// crypto/rand.Read never fails: it ends the process when it cannot fill buf.
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}()
