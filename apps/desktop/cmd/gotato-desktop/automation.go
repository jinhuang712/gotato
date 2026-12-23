//go:build e2e

package main

import (
	// The automation plugin lets a check drive the window on a screen through
	// the socket MYGO_AUTOMATION names. Only a build with the e2e tag links it,
	// so the app a person runs never listens.
	_ "github.com/egoist/mygo/plugins/automation"
)
