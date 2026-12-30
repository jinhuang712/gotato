//go:build !darwin

package pdf

import "image"

// Supported says that this system draws PDF.
const Supported = false

// Pages has no answer on this system.
func Pages(string) ([]Size, error) { return nil, ErrUnsupported }

// Draw has no answer on this system.
func Draw(string, int, int) (*image.RGBA, error) { return nil, ErrUnsupported }
