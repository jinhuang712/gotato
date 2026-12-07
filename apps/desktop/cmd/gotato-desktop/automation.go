//go:build e2e

package main

import (
	"log"

	// The automation plugin lets a check drive the window on a screen through
	// the socket MYGO_AUTOMATION names. Only a build with the e2e tag links it,
	// so the app a person runs never listens.
	_ "github.com/egoist/mygo/plugins/automation"
)

// A build with the e2e tag stamps each line of its log to the microsecond,
// so that a check reads the time between two frames from the lines
// MYGO_FRAME_STATS logs.
func init() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
}
