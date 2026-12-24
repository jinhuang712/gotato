package sandbox

import (
	"image"
	"slices"

	"github.com/jinhuang712/gotato/harness/internal/picture"
)

const (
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

// enlargeFor returns how many times places are enlarged to be sent: the most,
// up to detailEnlarge, at which each still fits l and they together take at
// most 1 in detailCostShare of the most pixels l reads, or 1 when they take
// more and, at their own size, no more than one image does. It returns 0 for
// places that take more than that, or of which one passes the edge of l.
func enlargeFor(places []image.Rectangle, l picture.Limits) int {
	pixels, edge := 0, 0
	for _, r := range places {
		pixels += r.Dx() * r.Dy()
		edge = max(edge, r.Dx(), r.Dy())
	}
	for factor := detailEnlarge; factor > 1; factor-- {
		if edge*factor <= l.Edge && pixels*factor*factor*detailCostShare <= l.Pixels {
			return factor
		}
	}
	if edge <= l.Edge && pixels <= l.Pixels {
		return 1
	}
	return 0
}

// regionFactor is how many times a region of area is enlarged to be sent as
// the first image of a call: 1 for a region that is not small.
func regionFactor(area image.Rectangle, l picture.Limits) int {
	return max(1, enlargeFor([]image.Rectangle{area}, l))
}

// detailShots returns places of img as images, each enlarged factor times
// and encoded as mime, or nil when they take more than left bytes together or
// one of them cannot be encoded: the first image then says what they would.
func detailShots(img *image.RGBA, places []image.Rectangle, factor int, mime string, left int) []shot {
	shots := make([]shot, 0, len(places))
	for _, r := range places {
		part := picture.PartOf(img, r)
		if factor > 1 {
			part = picture.Enlarge(part, r.Dx()*factor, r.Dy()*factor)
		}
		data, sent, err := picture.EncodeWithin(part, mime, left)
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
func partShots(img *image.RGBA, parts []image.Rectangle, mime string, l picture.Limits) []shot {
	if len(parts) == 0 || len(parts) > maxSentParts {
		return nil
	}
	return detailShots(img, parts, 1, mime, l.Bytes)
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
func withDetail(img *image.RGBA, first shot, l picture.Limits) (shots []shot, unsent []image.Rectangle) {
	if first.width > first.area.Dx() {
		return []shot{first}, nil
	}
	lost := picture.LostDetail(img, first.area, first.width, first.height)
	fine := lost
	if first.width*detailHalf > first.area.Dx() {
		fine = picture.LostDetail(img, first.area, first.area.Dx()/detailHalf, first.area.Dy()/detailHalf)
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
		if detail := detailShots(img, places, factor, first.mime, l.Bytes-len(first.data)); detail != nil {
			return append([]shot{first}, detail...), nil
		}
	}
	return []shot{first}, lost
}

// withDetailOfFile is withDetail for an image sent as its file, which is
// decoded only for this: a file it cannot decode is sent alone.
func withDetailOfFile(p picture.Picture, first shot, l picture.Limits) []shot {
	img, err := p.Decode()
	if err != nil {
		return []shot{first}
	}
	shots, _ := withDetail(img, first, l)
	return shots
}
