package sandbox

// orientationOf returns the EXIF orientation an image of mime states, upright
// for a format whose orientation view does not read.
//
// [LIMITATION] a WebP states one too, which stripWebP drops with its Exif: cameras write none, so such a file is sent as it is stored.
func orientationOf(data []byte, mime string) orientation {
	switch mime {
	case mimeJPEG:
		return jpegOrientation(data)
	case mimePNG:
		return pngOrientation(data)
	}
	return orientationUpright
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
