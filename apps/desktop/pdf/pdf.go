// Package pdf draws the pages of a PDF the way the system does, with the notes on
// them and what was filled into their forms.
//
// Each call opens the file anew, so nothing of it stays open and any goroutine may ask.
package pdf

import (
	"errors"
	"image"
	"math"
)

var (
	// ErrUnreadable is the error of a file that is no PDF, or a broken one.
	ErrUnreadable = errors.New("pdf: the file cannot be read as a PDF")
	// ErrLocked is the error of a PDF that opens with a password.
	ErrLocked = errors.New("pdf: the file needs a password")
	// ErrUnsupported is the error on a system that draws no PDF.
	ErrUnsupported = errors.New("pdf: this system draws no PDF")
)

// mostPixels is the most that one page takes, at 4 bytes each.
const mostPixels = 24_000_000

// Size is the size of a page in points, as it is read.
type Size struct{ Width, Height float64 }

// drawable reports whether a page has a size to draw it at.
func (s Size) drawable() bool {
	return s.Width > 0 && s.Height > 0 && !math.IsInf(s.Width, 0) && !math.IsInf(s.Height, 0)
}

// pixels is the picture of the page at a width.
func (s Size) pixels(width int) image.Rectangle {
	across := float64(max(width, 1))
	down := across * s.Height / s.Width
	// [LIVENESS] a page can claim any size, and its picture would take the machine's memory.
	if all := across * down; all > mostPixels {
		less := math.Sqrt(mostPixels / all)
		across, down = across*less, down*less
	}
	return image.Rect(0, 0, clampSide(across), clampSide(down))
}

// clampSide rounds the side of a picture to pixels, at least one.
func clampSide(side float64) int { return int(min(max(math.Round(side), 1), mostPixels)) }
