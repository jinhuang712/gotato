//go:build !unix

package cli

import "io"

func terminal(io.Writer) bool { return false }
