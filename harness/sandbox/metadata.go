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

// The layout of the TIFF structure an Exif segment holds.
const (
	tiffHeaderLen      = 8
	tiffEntryLen       = 12
	tiffEntryValue     = 8
	tiffCountLen       = 2
	tiffTagOrientation = 0x0112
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

// orientationOf returns the EXIF orientation an image of mime states, upright
// for a format whose orientation view does not read.
func orientationOf(data []byte, mime string) orientation {
	switch mime {
	case mimeJPEG:
		return jpegOrientation(data)
	case mimePNG:
		return pngOrientation(data)
	}
	return orientationUpright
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

// exifOrientation reads the orientation tag of IFD0 of a TIFF structure, or
// 0 when it has none.
func exifOrientation(tiff []byte) orientation {
	order := tiffOrder(tiff)
	if order == nil {
		return 0
	}
	value, ok := ifd0Value(tiff, order, tiffTagOrientation)
	if o := orientation(value); ok && o >= orientationUpright && o <= orientationLast {
		return o
	}
	return 0
}

// tiffOrder is the byte order a TIFF structure states, or nil when tiff is
// too short to be one.
func tiffOrder(tiff []byte) binary.ByteOrder {
	if len(tiff) < tiffHeaderLen {
		return nil
	}
	switch string(tiff[:2]) {
	case "II":
		return binary.LittleEndian
	case "MM":
		return binary.BigEndian
	}
	return nil
}

// ifd0Value returns the SHORT value of tag in IFD0 of a TIFF structure.
func ifd0Value(tiff []byte, order binary.ByteOrder, tag uint16) (uint16, bool) {
	ifd := int(order.Uint32(tiff[4:]))
	if ifd < tiffHeaderLen || ifd+tiffCountLen > len(tiff) {
		return 0, false
	}
	for k := range int(order.Uint16(tiff[ifd:])) {
		e := ifd + tiffCountLen + k*tiffEntryLen
		if e+tiffEntryLen > len(tiff) {
			return 0, false
		}
		if order.Uint16(tiff[e:]) == tag {
			return order.Uint16(tiff[e+tiffEntryValue:]), true
		}
	}
	return 0, false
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

// The layout of a PNG file.
const (
	pngSignatureLen = 8
	pngChunkHead    = 8 // the length and the type
	pngChunkCRC     = 4
)

// pngMetadataChunks are the PNG chunks that carry metadata.
var pngMetadataChunks = []string{"tEXt", "iTXt", "zTXt", "eXIf"}

// walkPNG calls visit with the type, the whole bytes and the data of each
// chunk of a PNG in turn, and reports whether the file could be walked.
func walkPNG(data []byte, visit func(kind string, whole, body []byte)) bool {
	if len(data) < pngSignatureLen {
		return false
	}
	for i := pngSignatureLen; i < len(data); {
		if i+pngChunkHead > len(data) {
			return false
		}
		end := i + pngChunkHead + int(binary.BigEndian.Uint32(data[i:])) + pngChunkCRC
		if end < i || end > len(data) {
			return false
		}
		visit(string(data[i+4:i+pngChunkHead]), data[i:end], data[i+pngChunkHead:end-pngChunkCRC])
		i = end
	}
	return true
}

// stripPNG returns a PNG without its text and Exif chunks.
func stripPNG(data []byte) ([]byte, bool) {
	out := slices.Clone(data[:min(len(data), pngSignatureLen)])
	ok := walkPNG(data, func(kind string, whole, _ []byte) {
		if !slices.Contains(pngMetadataChunks, kind) {
			out = append(out, whole...)
		}
	})
	if !ok {
		return nil, false
	}
	return out, true
}

// pngOrientation returns the EXIF orientation of a PNG's eXIf chunk, upright
// when it states none.
func pngOrientation(data []byte) orientation {
	turn := orientationUpright
	walkPNG(data, func(kind string, _, body []byte) {
		if kind != "eXIf" {
			return
		}
		if o := exifOrientation(body); o != 0 {
			turn = o
		}
	})
	return turn
}

// The layout of a WebP file.
const (
	webpHeaderLen = 12 // "RIFF", the size, "WEBP"
	webpChunkHead = 8  // the FourCC and the size
	// webpMetadataFlags are the Exif and XMP bits of a VP8X chunk's flags.
	webpMetadataFlags = 0x08 | 0x04
)

// webpMetadataChunks are the WebP chunks that carry metadata.
var webpMetadataChunks = []string{"EXIF", "XMP "}

// stripWebP returns a WebP without its Exif and XMP chunks, its VP8X flags
// and RIFF size made to match.
func stripWebP(data []byte) ([]byte, bool) {
	if len(data) < webpHeaderLen {
		return nil, false
	}
	out := slices.Clone(data[:webpHeaderLen])
	for i := webpHeaderLen; i < len(data); {
		end, ok := webpChunkEnd(data, i)
		if !ok {
			return nil, false
		}
		out = appendWebPChunk(out, data[i:end])
		i = end
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-webpChunkHead))
	return out, true
}

// webpChunkEnd returns where the WebP chunk at i ends, its pad byte
// included, or false when it runs past data.
func webpChunkEnd(data []byte, i int) (int, bool) {
	if i+webpChunkHead > len(data) {
		return 0, false
	}
	size := int(binary.LittleEndian.Uint32(data[i+4:]))
	end := i + webpChunkHead + size + size%2
	return end, end > i && end <= len(data)
}

// appendWebPChunk appends chunk to out unless it carries metadata, a VP8X
// chunk with its metadata flags cleared.
func appendWebPChunk(out, chunk []byte) []byte {
	fourCC := string(chunk[:4])
	if slices.Contains(webpMetadataChunks, fourCC) {
		return out
	}
	at := len(out)
	out = append(out, chunk...)
	if fourCC == "VP8X" && len(chunk) > webpChunkHead {
		out[at+webpChunkHead] &^= webpMetadataFlags
	}
	return out
}

// stripMetadata returns an image of mime without its metadata, or false when
// it cannot walk the file.
func stripMetadata(data []byte, mime string) ([]byte, bool) {
	switch mime {
	case mimeJPEG:
		return stripJPEG(data)
	case mimePNG:
		return stripPNG(data)
	case mimeWebP:
		return stripWebP(data)
	}
	return nil, false
}

// The layout of a WebP header that states the image's size.
const (
	webpSizeEnd   = 30
	webpSizeMask  = 0x3fff
	webpLossBits  = 14
	webpFormatEnd = 16
)

// webpSize reads the size of a WebP image from its header, or 0×0.
func webpSize(data []byte) (width, height int) {
	if len(data) < webpSizeEnd {
		return 0, 0
	}
	switch string(data[webpHeaderLen:webpFormatEnd]) {
	case "VP8X":
		return int(uint24(data[24:27])) + 1, int(uint24(data[27:30])) + 1
	case "VP8L":
		bits := binary.LittleEndian.Uint32(data[21:25])
		return int(bits&webpSizeMask) + 1, int(bits>>webpLossBits&webpSizeMask) + 1
	case "VP8 ":
		return int(binary.LittleEndian.Uint16(data[26:28]) & webpSizeMask), int(binary.LittleEndian.Uint16(data[28:30]) & webpSizeMask)
	}
	return 0, 0
}

// uint24 is three bytes read as a little-endian number.
func uint24(b []byte) uint32 { return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 }
