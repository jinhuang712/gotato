package window

import (
	"context"
	"errors"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/pdf"
)

const (
	// paperMost is the most width of a page of a PDF, and paperFoot the height of its
	// number under it.
	paperMost = 860
	paperFoot = 36
	// paperWait is how long the width of the pages rests before they are drawn anew,
	// since a drag of the edge changes it all the time.
	paperWait = 200 * time.Millisecond
	// paperHands is how many pages are drawn at the same time.
	paperHands = 2
)

// paperWhite is what a page is printed on, in light and dark.
var paperWhite = s.Hex("#ffffff")

// readPages are the sizes of the pages of the PDF at path.
func readPages(path string) ([]pdf.Size, error) {
	// [LIVENESS] the system would wait for a pipe until someone writes to it.
	if _, _, err := readStart(path, 1); err != nil {
		return nil, err
	}
	sizes, err := pdf.Pages(path)
	switch {
	case errors.Is(err, pdf.ErrLocked):
		return nil, errFileLocked
	case err != nil:
		return nil, errFileNoPDF
	}
	return sizes, nil
}

// pdfPage is a page of a PDF, counted from 0.
type pdfPage struct {
	no   int
	size pdf.Size
}

// pdfSheet is what was drawn of a page: nothing yet, its picture, or that it cannot be.
type pdfSheet struct {
	picture *ui.Bitmap
	failed  bool
}

// pdfPages builds the pages of a PDF, one under another. The system draws each as it
// comes near, and it goes as it leaves.
type pdfPages struct {
	v     *fileView
	pages []pdfPage
	width func() float32
	// middle is how far down the pages the middle of the view is.
	middle func() float32
	// hands has a place for each page that is being drawn.
	hands chan struct{}
}

func (v *fileView) paper(sizes []pdf.Size) {
	d := &pdfPages{v: v, hands: make(chan struct{}, paperHands)}
	for no, size := range sizes {
		d.pages = append(d.pages, pdfPage{no, size})
	}
	list := ui.List(func() []pdfPage { return d.pages }, func(p pdfPage) int { return p.no }, func(p pdfPage, _ ui.ListRow) { d.page(p) })
	size := list.Size()
	d.width = func() float32 { return min(paperMost, max(1, size.Get().Width-2*inspectionPad)) }
	d.middle = func() float32 { return v.place.Y() + size.Get().Height/2 }
	v.papers.Set(d)
	list.EstimatedRowHeight(paperMost).RowStyle(s.Width(s.Fill)).Label(v.name).Style(s.Grow(1), s.MinHeight(0), s.Padding(inspectionPad, 0), s.Background(colors.fill)).TrackScroll(v.place)
}

// tall is how high a page is on the screen.
func (d *pdfPages) tall(p pdfPage) float32 { return d.width() * float32(p.size.Height/p.size.Width) }

// current is the number of the page in the middle of the view, from 1.
func (d *pdfPages) current() int {
	middle, end := d.middle(), float32(inspectionPad)
	for _, p := range d.pages {
		if end += d.tall(p) + paperFoot; end > middle {
			return p.no + 1
		}
	}
	return len(d.pages)
}

// page builds a page over its number.
func (d *pdfPages) page(p pdfPage) {
	sheet := d.drawn(p)
	name := grouped(p.no+1) + " of " + grouped(len(d.pages))
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(d.width), s.Height(func() float32 { return d.tall(p) }), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(paperWhite),
			s.Shadow(s.BoxShadow{Spread: hairline, Color: colors.line2})).Children(func() {
			ui.DynamicOn(sheet.Get, func(got pdfSheet) {
				switch {
				case got.failed:
					hint("This page could not be drawn")
				case got.picture != nil:
					ui.Image(got.picture).Fit(ui.Contain).Label("Page "+name).Style(s.Width(s.Fill), s.Height(s.Fill))
				}
			})
		})
		ui.Row().Style(s.Height(paperFoot), s.Align(s.Center)).Children(func() { label(name) })
	})
}

// drawn is the picture of a page at the pixels it takes on the screen. As those change,
// the old picture stays until the new one is drawn.
func (d *pdfPages) drawn(p pdfPage) *ui.Signal[pdfSheet] {
	sheet := ui.NewSignal(pdfSheet{})
	ctx, cancel := context.WithCancel(d.v.a.daemon.ctx)
	stop := func() {}
	ui.OnCleanup(func() {
		stop()
		cancel()
	})
	clock, asked := ui.Current(), 0
	draw := func() {
		pixels := asked
		go func() {
			img := d.draw(ctx, p.no, pixels)
			d.v.a.daemon.post(func() {
				// [CONTRACT] a page that left, or that has another width by now, takes no late picture.
				if ctx.Err() == nil && pixels == asked {
					sheet.Set(img)
				}
			})
		}()
	}
	ui.Watch(func() int { return int(math.Ceil(float64(d.width() * d.v.density()))) }, func(pixels, _ int) {
		asked = pixels
		stop()
		if sheet.Peek().picture == nil {
			draw()
			return
		}
		stop = clock.After(paperWait, draw)
	})
	return sheet
}

// draw has the system draw a page. It blocks, and gives up once ctx ends.
func (d *pdfPages) draw(ctx context.Context, no, pixels int) pdfSheet {
	select {
	// [LIVENESS] a fast scroll past many pages would draw them all at once.
	case d.hands <- struct{}{}:
	case <-ctx.Done():
		return pdfSheet{}
	}
	defer func() { <-d.hands }()
	if ctx.Err() != nil {
		return pdfSheet{}
	}
	img, err := pdf.Draw(d.v.target.Path, no, pixels)
	if err != nil {
		return pdfSheet{failed: true}
	}
	return pdfSheet{picture: ui.NewBitmap(img)}
}
