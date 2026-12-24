package picture

// orientationOf returns the EXIF orientation an image of mime states, upright
// for a format whose orientation is not read.
//
// [LIMITATION] a WebP states one too, which stripWebP drops with its Exif: cameras write none, so such a file is sent as it is stored.
func orientationOf(data []byte, mime string) Orientation {
	switch mime {
	case MIMEJPEG:
		return jpegOrientation(data)
	case MIMEPNG:
		return pngOrientation(data)
	}
	return Upright
}

// stripMetadata returns an image of mime without its metadata, or false when
// it cannot walk the file.
func stripMetadata(data []byte, mime string) ([]byte, bool) {
	switch mime {
	case MIMEJPEG:
		return stripJPEG(data)
	case MIMEPNG:
		return stripPNG(data)
	case MIMEWebP:
		return stripWebP(data)
	}
	return nil, false
}
