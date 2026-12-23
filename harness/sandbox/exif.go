package sandbox

import (
	"encoding/binary"
)

// The layout of the TIFF structure an Exif segment holds.
const (
	tiffHeaderLen      = 8
	tiffEntryLen       = 12
	tiffEntryValue     = 8
	tiffCountLen       = 2
	tiffTagOrientation = 0x0112
)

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
