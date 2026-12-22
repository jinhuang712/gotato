package sandbox

import "image"

// tap is where a target pixel lies in the source, along one axis: between the
// pixels lo and hi, the share toward of the way from lo to hi.
type tap struct {
	lo, hi int
	toward float64
}

// pixelCenter is the offset from a pixel's leading edge to its center.
const pixelCenter = 0.5

// taps places m target pixels over n source pixels, from first.
func taps(first, n, m int) []tap {
	out := make([]tap, m)
	for i := range out {
		at := min(max((float64(i)+pixelCenter)*float64(n)/float64(m)-pixelCenter, 0), float64(n-1))
		lo := int(at)
		out[i] = tap{lo: first + lo, hi: first + min(lo+1, n-1), toward: at - float64(lo)}
	}
	return out
}

// enlarge returns src enlarged to width×height, each target pixel a blend of
// the 4 source pixels around it.
func enlarge(src *image.RGBA, width, height int) *image.RGBA {
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	columns := taps(b.Min.X, b.Dx(), width)
	for y, row := range taps(b.Min.Y, b.Dy(), height) {
		for x, col := range columns {
			upper := [2]int{src.PixOffset(col.lo, row.lo), src.PixOffset(col.hi, row.lo)}
			lower := [2]int{src.PixOffset(col.lo, row.hi), src.PixOffset(col.hi, row.hi)}
			o := out.PixOffset(x, y)
			for c := range 4 {
				top := between(src.Pix[upper[0]+c], src.Pix[upper[1]+c], col.toward)
				bottom := between(src.Pix[lower[0]+c], src.Pix[lower[1]+c], col.toward)
				out.Pix[o+c] = uint8(top + (bottom-top)*row.toward + roundUp)
			}
		}
	}
	return out
}

// roundUp is added to a value before it is cut to a whole number, to round it.
const roundUp = 0.5

// between is the value the share toward of the way from a to b.
func between(a, b uint8, toward float64) float64 {
	return float64(a) + (float64(b)-float64(a))*toward
}

// span is the source rows or columns, lo to hi-1, one target pixel averages.
type span struct{ lo, hi int }

// spans divides n source pixels, from first, among m target pixels.
func spans(first, n, m int) []span {
	out := make([]span, m)
	for i := range out {
		lo := i * n / m
		out[i] = span{first + lo, first + max((i+1)*n/m, lo+1)}
	}
	return out
}

// shrink returns src shrunk to width×height, each target pixel the average of
// the source pixels it covers, or src itself when it has that size.
func shrink(src *image.RGBA, width, height int) *image.RGBA {
	b := src.Bounds()
	if b.Dx() == width && b.Dy() == height {
		return src
	}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	columns := spans(b.Min.X, b.Dx(), width)
	for y, rows := range spans(b.Min.Y, b.Dy(), height) {
		for x, cols := range columns {
			averageBox(src, out, image.Pt(x, y), cols, rows)
		}
	}
	return out
}

// averageBox sets pixel at of out to the average of the box of in that cols
// and rows cover.
func averageBox(in, out *image.RGBA, at image.Point, cols, rows span) {
	var sum [4]int
	for sy := rows.lo; sy < rows.hi; sy++ {
		row := in.Pix[in.PixOffset(cols.lo, sy):]
		for i := range (cols.hi - cols.lo) * 4 {
			sum[i%4] += int(row[i])
		}
	}
	n := (cols.hi - cols.lo) * (rows.hi - rows.lo)
	o := out.PixOffset(at.X, at.Y)
	for c := range sum {
		out.Pix[o+c] = uint8(sum[c] / n)
	}
}
