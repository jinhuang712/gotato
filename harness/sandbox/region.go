package sandbox

import (
	"fmt"
	"image"
	"math"
	"strconv"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
)

const (
	// percent is the whole of an image along one axis, in the percent a
	// region is given in.
	percent = 100
	// permille is the whole of an image along one axis in tenths of a
	// percent, the precision view gives a region in.
	permille = 1000
	// tenthsPerPercent is the tenths of a percent in a percent.
	tenthsPerPercent = 10
)

// validRegion reports whether r is a part of an image: each edge between 0
// and 100, and the far edge beyond the near one.
func validRegion(r contract.ViewRegion) bool {
	return 0 <= r.Left && r.Left < r.Right && r.Right <= percent && 0 <= r.Top && r.Top < r.Bottom && r.Bottom <= percent
}

// describeInvalidRegion says why r is refused, with the rule it breaks.
func describeInvalidRegion(r contract.ViewRegion) string {
	return fmt.Sprintf("The region left=%g top=%g right=%g bottom=%g is not a part of the image. A region is in percent of the "+
		"image from its top-left corner, with 0 <= left < right <= 100 and 0 <= top < bottom <= 100.", r.Left, r.Top, r.Right, r.Bottom)
}

// pixelsOf returns the pixels of a width×height image that r covers: its
// near edges rounded down and its far edges up, and at least 1 pixel each way.
func pixelsOf(r contract.ViewRegion, width, height int) image.Rectangle {
	minX, maxX := pixelSpan(r.Left, r.Right, width)
	minY, maxY := pixelSpan(r.Top, r.Bottom, height)
	return image.Rect(minX, minY, maxX, maxY)
}

// pixelSpan returns the pixels from near to far percent of n pixels, rounded
// outward and within n, at least 1.
func pixelSpan(near, far float64, n int) (lo, hi int) {
	lo = min(max(int(math.Floor(near*float64(n)/percent)), 0), n-1)
	hi = min(max(int(math.Ceil(far*float64(n)/percent)), lo+1), n)
	return lo, hi
}

// tenthsRect is a rectangle in tenths of a percent of an image.
type tenthsRect struct{ left, top, right, bottom int }

// tenthsOf returns r, a part of a width×height image, in tenths of a percent
// of it, rounded outward so it still covers r.
func tenthsOf(r image.Rectangle, width, height int) tenthsRect {
	return tenthsRect{
		left:   r.Min.X * permille / width,
		top:    r.Min.Y * permille / height,
		right:  (r.Max.X*permille + width - 1) / width,
		bottom: (r.Max.Y*permille + height - 1) / height,
	}
}

// formatTenths writes n tenths of a percent as a number with at most one
// decimal and no trailing zero.
func formatTenths(n int) string {
	return strconv.FormatFloat(float64(n)/tenthsPerPercent, 'f', -1, 64)
}

// describe is t as the text of a result: left=… top=… right=… bottom=….
func (t tenthsRect) describe() string {
	return fmt.Sprintf("left=%s top=%s right=%s bottom=%s", formatTenths(t.left), formatTenths(t.top), formatTenths(t.right), formatTenths(t.bottom))
}

// region is t as a call takes it.
func (t tenthsRect) region() contract.ViewRegion {
	return contract.ViewRegion{
		Left: float64(t.left) / tenthsPerPercent, Top: float64(t.top) / tenthsPerPercent,
		Right: float64(t.right) / tenthsPerPercent, Bottom: float64(t.bottom) / tenthsPerPercent,
	}
}

// regionSlack is the pixels a listed region can grow along an axis of n
// pixels once given in tenths of a percent and read back: up to a tenth of a
// percent, and a pixel of rounding each way, on each side.
func regionSlack(n int) int {
	const sides, roundings = 2, 2
	return sides * (n/permille + roundings)
}

// listedLimits returns l narrowed so that a part of a width×height image
// within it still fits l after it grows by its regionSlack, or false when
// nothing would.
func listedLimits(l picture.Limits, width, height int) (picture.Limits, bool) {
	sx, sy := regionSlack(width), regionSlack(height)
	narrow := picture.Limits{Edge: l.Edge - max(sx, sy), Pixels: l.Pixels - l.Edge*(sx+sy) - sx*sy, Bytes: l.Bytes}
	return narrow, narrow.Edge > 0 && narrow.Pixels > 0
}

// readingParts cuts area of a width×height image into the fewest parts that
// each fit l when viewed as a region, or returns nil when that takes more
// than maxTiles.
func readingParts(area image.Rectangle, width, height int, l picture.Limits) []image.Rectangle {
	narrow, ok := listedLimits(l, width, height)
	if !ok {
		return nil
	}
	return planTiles(area, narrow)
}

// regionsOf returns parts of a width×height image as the regions that view
// them, in percent of the image.
func regionsOf(parts []image.Rectangle, width, height int) []tenthsRect {
	out := make([]tenthsRect, 0, len(parts))
	for _, part := range parts {
		out = append(out, tenthsOf(part, width, height))
	}
	return out
}
