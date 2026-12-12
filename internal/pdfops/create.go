package pdfops

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"golang.org/x/text/encoding/charmap"
)

// ImagesToPDF writes one page per image (JPEG, PNG, TIFF, WebP), each page
// sized to its image.
func ImagesToPDF(ctx context.Context, out string, images ...string) error {
	if len(images) == 0 {
		return fmt.Errorf("%w: no images", ErrInvalidPages)
	}
	_ = os.Remove(out)
	return wrap(api.ImportImagesFile(ctx, images, out, api.DefaultImportConfig(), conf()))
}

// Text layout for TextToPDF: A4 portrait, Courier 10pt.
const (
	pageW, pageH  = 595.0, 842.0
	marginX       = 56.0
	marginY       = 60.0
	fontSize      = 10.0
	lineHeight    = 13.0
	charWidth     = 6.0 // Courier advance width at 10pt
	charsPerLine  = 80  // (pageW - 2*marginX) / charWidth, rounded down
	linesPerPage  = 55  // (pageH - 2*marginY) / lineHeight, rounded down
	maxTextPages  = 2000
	tabWidthChars = 4
)

// TextToPDF renders plain text (or Markdown source) into a simple paginated
// PDF with real text, so it is searchable and selectable. Characters outside
// Windows-1252 are replaced with "?".
func TextToPDF(out, text string) error {
	lines := wrapText(text, charsPerLine)
	var pages [][]string
	for len(lines) > 0 && len(pages) < maxTextPages {
		n := min(linesPerPage, len(lines))
		pages = append(pages, lines[:n])
		lines = lines[n:]
	}
	if len(pages) == 0 {
		pages = [][]string{{""}}
	}
	return os.WriteFile(out, buildTextPDF(pages), 0o644)
}

func wrapText(text string, width int) []string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	text = strings.ReplaceAll(text, "\t", strings.Repeat(" ", tabWidthChars))
	var out []string
	for _, para := range strings.Split(text, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		for utf8.RuneCountInString(para) > width {
			r := []rune(para)
			cut := width
			for i := width; i > width/2; i-- {
				if r[i] == ' ' {
					cut = i
					break
				}
			}
			out = append(out, strings.TrimRight(string(r[:cut]), " "))
			para = strings.TrimLeft(string(r[cut:]), " ")
		}
		out = append(out, para)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

func pdfString(s string) string {
	enc := charmap.Windows1252.NewEncoder()
	var b strings.Builder
	b.WriteByte('(')
	for _, r := range s {
		var c byte = '?'
		if e, err := enc.Bytes([]byte(string(r))); err == nil && len(e) == 1 {
			c = e[0]
		}
		switch c {
		case '(', ')', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			if c < 0x20 || c >= 0x80 {
				fmt.Fprintf(&b, "\\%03o", c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte(')')
	return b.String()
}

func buildTextPDF(pages [][]string) []byte {
	// Object layout: 1 catalog, 2 pages, 3 font, then (page, contents) pairs.
	n := len(pages)
	objs := make([]string, 3+2*n)
	kids := make([]string, n)
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	objs[0] = "<< /Type /Catalog /Pages 2 0 R >>"
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n)
	objs[2] = "<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>"
	for i, lines := range pages {
		var c bytes.Buffer
		fmt.Fprintf(&c, "BT /F1 %.1f Tf %.1f TL %.1f %.1f Td\n", fontSize, lineHeight, marginX, pageH-marginY)
		for _, l := range lines {
			fmt.Fprintf(&c, "%s Tj T*\n", pdfString(l))
		}
		c.WriteString("ET")
		objs[3+2*i] = fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.0f %.0f] /Contents %d 0 R /Resources << /Font << /F1 3 0 R >> >> >>",
			pageW, pageH, 5+2*i)
		objs[4+2*i] = fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", c.Len(), c.String())
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}
