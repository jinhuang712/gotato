package sandbox

import (
	"bytes"
	"encoding/binary"
	"slices"
)

// The JPEG markers view reads.
const (
	jpegMarkerStart = 0xFF
	jpegSOS         = 0xDA // start of scan: the image data follows
	jpegAPP0        = 0xE0 // JFIF
	jpegAPP1        = 0xE1 // Exif, XMP
	jpegAPP2        = 0xE2 // ICC profile, among others
	jpegAPP14       = 0xEE // Adobe color transform
	jpegAPP15       = 0xEF
	jpegCOM         = 0xFE // comment
	jpegRST0        = 0xD0 // restart markers, 0xD0 to 0xD7, carry no length
	jpegRST7        = 0xD7
	jpegTEM         = 0x01 // a marker that carries no length
	jpegSOILen      = 2
	jpegHeaderLen   = 4 // the marker and the length
)

// The heads of the JPEG segments view looks into.
var (
	exifHead = []byte("Exif\x00\x00")
	iccHead  = []byte("ICC_PROFILE\x00")
)

// jpegSegment is one segment of a JPEG header: its marker, the whole segment
// and its body.
type jpegSegment struct {
	marker byte
	whole  []byte
	body   []byte
}

// jpegSegments returns the segments of a JPEG up to the start of its scan,
// and where the scan starts; ok is false when data is not a JPEG it can walk.
func jpegSegments(data []byte) (segments []jpegSegment, scan int, ok bool) {
	i := jpegSOILen
	for i+jpegHeaderLen <= len(data) {
		if data[i] != jpegMarkerStart {
			return nil, 0, false
		}
		marker := data[i+1]
		switch {
		case marker == jpegMarkerStart: // a fill byte
			i++
			continue
		case marker == jpegSOS:
			return segments, i, true
		case marker == jpegTEM || (marker >= jpegRST0 && marker <= jpegRST7):
			i += 2
			continue
		}
		end := i + 2 + int(binary.BigEndian.Uint16(data[i+2:]))
		if end < i+jpegHeaderLen || end > len(data) {
			return nil, 0, false
		}
		segments = append(segments, jpegSegment{marker: marker, whole: data[i:end], body: data[i+jpegHeaderLen : end]})
		i = end
	}
	return nil, 0, false
}

// jpegOrientation returns the EXIF orientation of a JPEG, upright when it
// states none.
func jpegOrientation(data []byte) orientation {
	segments, _, _ := jpegSegments(data)
	for _, seg := range segments {
		if seg.marker != jpegAPP1 || !bytes.HasPrefix(seg.body, exifHead) {
			continue
		}
		if o := exifOrientation(seg.body[len(exifHead):]); o != 0 {
			return o
		}
	}
	return orientationUpright
}

// keepJPEGSegment reports whether a segment of a JPEG carries no metadata:
// it keeps the tables, JFIF, an ICC profile and Adobe's color transform, and
// drops Exif, XMP, IPTC, comments and every other application segment.
func keepJPEGSegment(seg jpegSegment) bool {
	switch {
	case seg.marker == jpegCOM:
		return false
	case seg.marker == jpegAPP0, seg.marker == jpegAPP14:
		return true
	case seg.marker == jpegAPP2:
		return bytes.HasPrefix(seg.body, iccHead)
	case seg.marker >= jpegAPP0 && seg.marker <= jpegAPP15:
		return false
	}
	return true
}

// stripJPEG returns a JPEG without its metadata segments.
func stripJPEG(data []byte) ([]byte, bool) {
	segments, scan, ok := jpegSegments(data)
	if !ok {
		return nil, false
	}
	out := slices.Clone(data[:jpegSOILen])
	for _, seg := range segments {
		if keepJPEGSegment(seg) {
			out = append(out, seg.whole...)
		}
	}
	return append(out, data[scan:]...), true
}
