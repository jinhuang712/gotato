// Package pdftest writes small PDFs for tests.
package pdftest

import (
	"bytes"
	"fmt"
	"strings"
)

// Page is a page of a PDF.
type Page struct {
	Width, Height int
	// Turn is how far a reader turns the page clockwise, in degrees.
	Turn int
	// Draws are the drawing operators of the page, and Field those of a signature
	// over all of it, "" for none.
	Draws, Field string
}

// file is a PDF as it is written: its objects, numbered from 1.
type file struct {
	bytes.Buffer
	starts []int
}

func (f *file) object(format string, args ...any) {
	f.starts = append(f.starts, f.Len())
	fmt.Fprintf(f, "%d 0 obj\n"+format+"\nendobj\n", append([]any{len(f.starts)}, args...)...)
}

func (f *file) stream(dict, data string) {
	f.object("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data)
}

// end writes the table of the objects, and what the file says of itself.
func (f *file) end(trailer string) []byte {
	table := f.Len()
	fmt.Fprintf(f, "xref\n0 %d\n0000000000 65535 f \n", len(f.starts)+1)
	for _, at := range f.starts {
		fmt.Fprintf(f, "%010d 00000 n \n", at)
	}
	fmt.Fprintf(f, "trailer\n<< /Size %d /Root 1 0 R %s >>\nstartxref\n%d\n%%%%EOF\n", len(f.starts)+1, trailer, table)
	return f.Bytes()
}

// The objects of a file: its catalog and its list of pages, then those of each page.
const (
	firstPage = 3
	eachPage  = 4
)

// fonts are what the operators of a page and of a field can write with.
const fonts = "/Resources << /Font << /F << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> /B << /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >> >> >>"

func write(pages []Page) *file {
	f := &file{}
	f.WriteString("%PDF-1.7\n")
	var kids, fields []string
	for i, p := range pages {
		at := firstPage + i*eachPage
		kids = append(kids, fmt.Sprintf("%d 0 R", at))
		if p.Field != "" {
			fields = append(fields, fmt.Sprintf("%d 0 R", at+2))
		}
	}
	f.object("<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [%s] >> >>", strings.Join(fields, " "))
	f.object("<< /Type /Pages /Kids [%s] /Count %d %s >>", strings.Join(kids, " "), len(pages), fonts)
	for i, p := range pages {
		at := firstPage + i*eachPage
		notes := ""
		if p.Field != "" {
			notes = fmt.Sprintf("/Annots [%d 0 R]", at+2)
		}
		f.object("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Rotate %d /Contents %d 0 R %s >>", p.Width, p.Height, p.Turn, at+1, notes)
		f.stream("", p.Draws)
		f.object("<< /Type /Annot /Subtype /Widget /FT /Sig /T (field%d) /F 4 /Rect [0 0 %d %d] /P %d 0 R /AP << /N %d 0 R >> >>", i, p.Width, p.Height, at, at+3)
		f.stream(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 %d %d] %s", p.Width, p.Height, fonts), p.Field)
	}
	return f
}

// File is a PDF of some pages.
func File(pages ...Page) []byte { return write(pages).end("") }

// Locked is a PDF that opens with a password.
func Locked() []byte {
	f := write([]Page{{Width: 100, Height: 200}})
	key := strings.Repeat("5A", 32)
	f.object("<< /Filter /Standard /V 1 /R 2 /O <%s> /U <%s> /P -4 >>", key, key)
	return f.end(fmt.Sprintf("/Encrypt %d 0 R /ID [<%s> <%s>]", len(f.starts), key[:32], key[:32]))
}
