package picture

import (
	"encoding/binary"
	"slices"
)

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
