package sandbox

import (
	"encoding/binary"
	"slices"
)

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
