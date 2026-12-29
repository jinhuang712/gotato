//go:build !unix

package cli

import (
	"io"
	"os"
)

func terminal(io.Writer) bool           { return false }
func temporaryStopSignals() []os.Signal { return nil }
