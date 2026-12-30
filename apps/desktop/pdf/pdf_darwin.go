package pdf

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Supported says that this system draws PDF.
const Supported = true

const (
	kitPath      = "/System/Library/Frameworks/PDFKit.framework/PDFKit"
	graphicsPath = "/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics"
	// cropBox is the part of a page that a reader shows.
	cropBox = 1
	// bitsEach are those of one color of a pixel, and pixelLayout red, green, blue
	// and alpha in this order, as image.RGBA has them.
	bitsEach    = 8
	pixelBytes  = 4
	pixelLayout = 1 | 4<<12
	halfTurn    = 180
)

// drawable reports whether a page has a size to draw it at.
func (s Size) drawable() bool {
	return s.Width > 0 && s.Height > 0 && !math.IsInf(s.Width, 0) && !math.IsInf(s.Height, 0)
}

// rect is a CGRect.
type rect struct{ X, Y, Width, Height float64 }

// system are the functions of CoreGraphics, which load reads once.
type system struct {
	colorSpace     func() uintptr
	freeColorSpace func(space uintptr)
	context        func(data unsafe.Pointer, width, height, bits, stride uint, space uintptr, layout uint32) uintptr
	freeContext    func(context uintptr)
	fillColor      func(context uintptr, red, green, blue, alpha float64)
	fillRect       func(context uintptr, area rect)
	scale          func(context uintptr, x, y float64)
}

var load = sync.OnceValues(func() (*system, error) {
	if _, err := purego.Dlopen(kitPath, purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
		return nil, fmt.Errorf("pdf: %w", err)
	}
	lib, err := purego.Dlopen(graphicsPath, purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil, fmt.Errorf("pdf: %w", err)
	}
	var sys system
	for name, fn := range map[string]any{
		"CGColorSpaceCreateDeviceRGB": &sys.colorSpace,
		"CGColorSpaceRelease":         &sys.freeColorSpace,
		"CGBitmapContextCreate":       &sys.context,
		"CGContextRelease":            &sys.freeContext,
		"CGContextSetRGBFillColor":    &sys.fillColor,
		"CGContextFillRect":           &sys.fillRect,
		"CGContextScaleCTM":           &sys.scale,
	} {
		purego.RegisterLibFunc(fn, lib, name)
	}
	return &sys, nil
})

func selector(name string) objc.SEL { return objc.RegisterName(name) }

// open reads the document at path, and hands it to use, which may keep none of it.
func open(path string, use func(document objc.ID, count int) error) error {
	// The pool of what the system makes on the way belongs to one thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(selector("new"))
	defer pool.Send(selector("drain"))
	name := objc.ID(objc.GetClass("NSString")).Send(selector("stringWithUTF8String:"), path)
	url := objc.ID(objc.GetClass("NSURL")).Send(selector("fileURLWithPath:"), name)
	document := objc.ID(objc.GetClass("PDFDocument")).Send(selector("alloc")).Send(selector("initWithURL:"), url)
	if document == 0 {
		return ErrUnreadable
	}
	defer document.Send(selector("release"))
	if objc.Send[bool](document, selector("isLocked")) {
		return ErrLocked
	}
	return use(document, objc.Send[int](document, selector("pageCount")))
}

// sizeOf is the size of a page as it is read: a page on its side is turned upright.
func sizeOf(page objc.ID) Size {
	box := objc.Send[rect](page, selector("boundsForBox:"), cropBox)
	if objc.Send[int](page, selector("rotation"))%halfTurn != 0 {
		box.Width, box.Height = box.Height, box.Width
	}
	return Size{Width: box.Width, Height: box.Height}
}

// Pages are the sizes of the pages of the PDF at path, in points.
func Pages(path string) ([]Size, error) {
	if _, err := load(); err != nil {
		return nil, err
	}
	var sizes []Size
	err := open(path, func(document objc.ID, count int) error {
		for i := range count {
			size := sizeOf(document.Send(selector("pageAtIndex:"), i))
			if !size.drawable() {
				return ErrUnreadable
			}
			sizes = append(sizes, size)
		}
		return nil
	})
	if err == nil && len(sizes) == 0 {
		err = ErrUnreadable
	}
	return sizes, err
}

// Draw draws a page of the PDF at path, counted from 0, on white paper and width pixels
// wide.
func Draw(path string, page, width int) (*image.RGBA, error) {
	sys, err := load()
	if err != nil {
		return nil, err
	}
	var img *image.RGBA
	err = open(path, func(document objc.ID, count int) error {
		if page < 0 || page >= count {
			return ErrUnreadable
		}
		of := document.Send(selector("pageAtIndex:"), page)
		size := sizeOf(of)
		if !size.drawable() {
			return ErrUnreadable
		}
		img = image.NewRGBA(size.pixels(width))
		return sys.draw(img, of, size)
	})
	if err != nil {
		return nil, err
	}
	return img, nil
}

// draw draws a page over the whole of img.
func (sys *system) draw(img *image.RGBA, page objc.ID, size Size) error {
	space := sys.colorSpace()
	defer sys.freeColorSpace(space)
	var pin runtime.Pinner
	pin.Pin(&img.Pix[0])
	defer pin.Unpin()
	across, down := img.Rect.Dx(), img.Rect.Dy()
	context := sys.context(unsafe.Pointer(&img.Pix[0]), uint(across), uint(down), bitsEach, uint(across*pixelBytes), space, pixelLayout)
	if context == 0 {
		return ErrUnreadable
	}
	defer sys.freeContext(context)
	sys.fillColor(context, 1, 1, 1, 1)
	sys.fillRect(context, rect{Width: float64(across), Height: float64(down)})
	sys.scale(context, float64(across)/size.Width, float64(down)/size.Height)
	page.Send(selector("drawWithBox:toContext:"), cropBox, context)
	return nil
}
