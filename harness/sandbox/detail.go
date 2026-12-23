package sandbox

import (
	"cmp"
	"image"
	"slices"
)

const (
	// detailBlock is the side of the squares an image is read in for the
	// detail a shrinking loses.
	detailBlock = 64
	// detailFlat is the contrast, the variance of its gray values, below
	// which a block holds nothing a shrinking could lose.
	detailFlat = 1
	// detailLostShare is the share of a block's contrast, in tenths, from
	// which the block has lost its detail: the edges of large print lose
	// under 1 tenth, and print a shrinking wipes out loses from 3 up.
	detailLostShare = 3
	tenths          = 10
	// detailCostShare is the part of the most pixels a model reads, 1 in
	// this many, that the enlarged parts of a call may take together: they
	// then add at most a tenth to what the largest image costs.
	detailCostShare = 10
	// detailHalf is the shrinking that tells fine detail from the rest: an
	// image 1 in this many of its size would lose it.
	detailHalf = 2
	// detailEnlarge is the most times a small part is enlarged to be sent:
	// what two models asked for most often when they chose a factor for
	// small print themselves.
	detailEnlarge = 3
	// maxDetailPlaces is the most places of fine detail a call sends after
	// its image.
	maxDetailPlaces = 8
)

// The weights of red, green and blue in a gray value, in thousandths.
const (
	grayRed, grayGreen, grayBlue = 299, 587, 114
	thousandths                  = 1000
)

// grayImage is the gray values of an image of w×h pixels, row by row.
type grayImage struct {
	pix  []float32
	w, h int
}

// grayOf returns the gray values of area of img.
func grayOf(img *image.RGBA, area image.Rectangle) grayImage {
	g := grayImage{pix: make([]float32, 0, area.Dx()*area.Dy()), w: area.Dx(), h: area.Dy()}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		row := img.Pix[img.PixOffset(area.Min.X, y):][:g.w*4]
		for x := 0; x < len(row); x += 4 {
			g.pix = append(g.pix, float32(grayRed*int(row[x])+grayGreen*int(row[x+1])+grayBlue*int(row[x+2]))/thousandths)
		}
	}
	return g
}

// shrunk returns g shrunk to width×height, each value the average of the
// values it covers, as shrink does to an image.
func (g grayImage) shrunk(width, height int) grayImage {
	out := grayImage{pix: make([]float32, 0, width*height), w: width, h: height}
	columns := spans(0, g.w, width)
	for _, rows := range spans(0, g.h, height) {
		for _, cols := range columns {
			var sum float32
			for y := rows.lo; y < rows.hi; y++ {
				for _, v := range g.pix[y*g.w+cols.lo : y*g.w+cols.hi] {
					sum += v
				}
			}
			out.pix = append(out.pix, sum/float32((cols.hi-cols.lo)*(rows.hi-rows.lo)))
		}
	}
	return out
}

// shrinking is an image and what is left of it when it is sent smaller.
type shrinking struct {
	full, small   grayImage
	columns, rows []tap
}

// blockSums is what the pixels of a part of an image add up to: their count,
// their gray values and the squares of these, and the squares of what each
// lost.
type blockSums struct{ n, sum, squares, lost float64 }

// plus returns the sums of b and o together.
func (b blockSums) plus(o blockSums) blockSums {
	return blockSums{n: b.n + o.n, sum: b.sum + o.sum, squares: b.squares + o.squares, lost: b.lost + o.lost}
}

// contrast is the variance of the gray values.
func (b blockSums) contrast() float64 {
	if b.n == 0 {
		return 0
	}
	return b.squares/b.n - (b.sum/b.n)*(b.sum/b.n)
}

// sums adds up the pixels of s in r, each with what it lost: how far it is
// from the small image enlarged again.
func (s shrinking) sums(r image.Rectangle) blockSums {
	var sum, squares, lost float64
	fullPix, fullW := s.full.pix, s.full.w
	smallPix, smallW := s.small.pix, s.small.w
	cols := s.columns[r.Min.X:r.Max.X]
	for y := r.Min.Y; y < r.Max.Y; y++ {
		fullRow := fullPix[y*fullW+r.Min.X : y*fullW+r.Max.X]
		row := s.rows[y]
		upper := smallPix[row.lo*smallW:]
		lower := smallPix[row.hi*smallW:]
		rowT := float32(row.toward)
		for i, col := range cols {
			colT := float32(col.toward)
			top := upper[col.lo] + (upper[col.hi]-upper[col.lo])*colT
			bottom := lower[col.lo] + (lower[col.hi]-lower[col.lo])*colT
			back := float64(top + (bottom-top)*rowT)
			v := float64(fullRow[i])
			diff := v - back
			sum += v
			squares += v * v
			lost += diff * diff
		}
	}
	return blockSums{n: float64(r.Dx() * r.Dy()), sum: sum, squares: squares, lost: lost}
}

// blockGrid is the sums of each block of an image, row by row.
type blockGrid struct {
	blocks     []blockSums
	cols, rows int
}

// grid adds s up block by block.
func (s shrinking) grid() blockGrid {
	whole := image.Rect(0, 0, s.full.w, s.full.h)
	g := blockGrid{cols: (s.full.w + detailBlock - 1) / detailBlock, rows: (s.full.h + detailBlock - 1) / detailBlock}
	for by := range g.rows {
		for bx := range g.cols {
			at := image.Pt(bx, by)
			block := image.Rectangle{Min: at.Mul(detailBlock), Max: at.Add(image.Pt(1, 1)).Mul(detailBlock)}
			g.blocks = append(g.blocks, s.sums(block.Intersect(whole)))
		}
	}
	return g
}

// around returns the sums of the block at and of the blocks that touch it.
func (g blockGrid) around(at image.Point) blockSums {
	var b blockSums
	for y := max(at.Y-1, 0); y <= min(at.Y+1, g.rows-1); y++ {
		for x := max(at.X-1, 0); x <= min(at.X+1, g.cols-1); x++ {
			b = b.plus(g.blocks[y*g.cols+x])
		}
	}
	return b
}

// lostBlock is a block of an image whose detail a shrinking loses: its place
// in the grid of blocks, and the contrast that did not come back.
type lostBlock struct {
	at   image.Point
	lost float64
}

// lostBlocks returns the blocks that lost their detail: those that lost
// detailLostShare tenths of their contrast, or of the contrast around them
// where that is more, since an edge that only grazes a block is little beside
// the shape it belongs to.
func (g blockGrid) lostBlocks() []lostBlock {
	var blocks []lostBlock
	for i, b := range g.blocks {
		at := image.Pt(i%g.cols, i/g.cols)
		contrast := max(b.contrast(), g.around(at).contrast())
		if contrast >= detailFlat && b.lost/b.n*tenths >= contrast*detailLostShare {
			blocks = append(blocks, lostBlock{at: at, lost: b.lost})
		}
	}
	return blocks
}

// lostPlace is blocks that touch: their bounds in the grid of blocks, and
// what they lost together.
type lostPlace struct {
	blocks image.Rectangle
	lost   float64
}

// placesOf joins the blocks that touch, by a side or a corner, into places.
func placesOf(blocks []lostBlock) []lostPlace {
	var places []lostPlace
	for _, b := range blocks {
		joined := lostPlace{blocks: image.Rectangle{Min: b.at, Max: b.at.Add(image.Pt(1, 1))}, lost: b.lost}
		places = slices.DeleteFunc(places, func(p lostPlace) bool {
			if !p.blocks.Overlaps(joined.blocks.Inset(-1)) {
				return false
			}
			joined = lostPlace{blocks: joined.blocks.Union(p.blocks), lost: joined.lost + p.lost}
			return true
		})
		places = append(places, joined)
	}
	return places
}

// lostDetail returns the places of area of img, the one that lost most
// first, whose detail is lost when area is sent at width×height: fine print
// that a model cannot read in the shrunk image and can in a region. It
// returns none for an area sent at its own size.
func lostDetail(img *image.RGBA, area image.Rectangle, width, height int) []image.Rectangle {
	if width >= area.Dx() || height >= area.Dy() || width <= 0 || height <= 0 {
		return nil
	}
	full := grayOf(img, area)
	s := shrinking{full: full, small: full.shrunk(width, height), columns: taps(0, width, full.w), rows: taps(0, height, full.h)}
	places := placesOf(s.grid().lostBlocks())
	slices.SortStableFunc(places, func(a, b lostPlace) int { return cmp.Compare(b.lost, a.lost) })
	out := make([]image.Rectangle, 0, len(places))
	for _, p := range places {
		r := image.Rectangle{Min: p.blocks.Min.Mul(detailBlock), Max: p.blocks.Max.Mul(detailBlock)}
		// Print goes on a little into the blocks beside those that lost it, so a place takes half a block more on each side.
		out = append(out, r.Inset(-detailBlock/2).Add(area.Min).Intersect(area))
	}
	return out
}

// enlargeFor returns how many times places are enlarged to be sent: the most,
// up to detailEnlarge, at which each still fits l and they together take at
// most 1 in detailCostShare of the most pixels l reads, or 1 when they take
// more and, at their own size, no more than one image does. It returns 0 for
// places that take more than that, or of which one passes the edge of l.
func enlargeFor(places []image.Rectangle, l imageLimits) int {
	pixels, edge := 0, 0
	for _, r := range places {
		pixels += r.Dx() * r.Dy()
		edge = max(edge, r.Dx(), r.Dy())
	}
	for factor := detailEnlarge; factor > 1; factor-- {
		if edge*factor <= l.edge && pixels*factor*factor*detailCostShare <= l.pixels {
			return factor
		}
	}
	if edge <= l.edge && pixels <= l.pixels {
		return 1
	}
	return 0
}

// regionFactor is how many times a region of area is enlarged to be sent as
// the first image of a call: 1 for a region that is not small.
func regionFactor(area image.Rectangle, l imageLimits) int {
	return max(1, enlargeFor([]image.Rectangle{area}, l))
}

// detailShots returns places of img as images, each enlarged factor times
// and encoded as mime, or nil when they take more than left bytes together or
// one of them cannot be encoded: the first image then says what they would.
func detailShots(img *image.RGBA, places []image.Rectangle, factor int, mime string, left int) []shot {
	shots := make([]shot, 0, len(places))
	for _, r := range places {
		part := partOf(img, r)
		if factor > 1 {
			part = enlarge(part, r.Dx()*factor, r.Dy()*factor)
		}
		data, sent, err := encodeWithin(part, mime, left)
		if err != nil || len(data) > left {
			return nil
		}
		left -= len(data)
		shots = append(shots, shot{area: r, width: r.Dx() * factor, height: r.Dy() * factor, mime: sent, data: data, detail: true})
	}
	return shots
}

// maxSentParts is the most parts view sends in place of an image whose fine
// detail a shrinking loses all over: each costs up to what a whole image
// costs, so a call costs at most this many images.
const maxSentParts = 4

// partShots returns parts of img as images at scale 1, encoded as mime, to
// send in place of the image they cover, or nil when they are more than
// maxSentParts or take more than a result holds.
func partShots(img *image.RGBA, parts []image.Rectangle, mime string, l imageLimits) []shot {
	if len(parts) == 0 || len(parts) > maxSentParts {
		return nil
	}
	return detailShots(img, parts, 1, mime, l.bytes)
}

// holding returns the parts that hold one of places.
func holding(parts, places []image.Rectangle) []image.Rectangle {
	out := make([]image.Rectangle, 0, len(parts))
	for _, part := range parts {
		if slices.ContainsFunc(places, part.Overlaps) {
			out = append(out, part)
		}
	}
	return out
}

// withDetail returns first, an image cut from img, with the places of its
// fine detail after it, enlarged: the detail an image half its size would
// lose, which a model enlarges for itself when it is sent as it is, or, when
// those places are too many to send, the detail first lost by being shrunk.
// An image sent enlarged is its own detail. It returns first alone, with the
// places where it lost detail, when those are more than a call sends.
func withDetail(img *image.RGBA, first shot, l imageLimits) (shots []shot, unsent []image.Rectangle) {
	if first.width > first.area.Dx() {
		return []shot{first}, nil
	}
	lost := lostDetail(img, first.area, first.width, first.height)
	fine := lost
	if first.width*detailHalf > first.area.Dx() {
		fine = lostDetail(img, first.area, first.area.Dx()/detailHalf, first.area.Dy()/detailHalf)
	}
	for _, places := range [][]image.Rectangle{fine, lost} {
		// [LIVENESS] a provider refuses a request past a number of images, so a call sends a bounded number of places.
		if len(places) == 0 || len(places) > maxDetailPlaces {
			continue
		}
		// A place is sent again only larger than first shows it.
		factor := enlargeFor(places, l)
		if factor*first.area.Dx() <= first.width {
			continue
		}
		if detail := detailShots(img, places, factor, first.mime, l.bytes-len(first.data)); detail != nil {
			return append([]shot{first}, detail...), nil
		}
	}
	return []shot{first}, lost
}

// withDetailOfFile is withDetail for an image sent as its file, which is
// decoded only for this: a file it cannot decode is sent alone.
func withDetailOfFile(p picture, first shot, l imageLimits) []shot {
	img, err := p.decode()
	if err != nil {
		return []shot{first}
	}
	shots, _ := withDetail(img, first, l)
	return shots
}
