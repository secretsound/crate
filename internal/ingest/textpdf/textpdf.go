// Package textpdf writes simple text-only PDFs (A4, standard fonts) with no
// external tools. It is the fallback renderer for emails when no browser
// engine is installed.
package textpdf

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Field is a bold label with a value, shown in the header block.
type Field struct{ Label, Value string }

// Doc describes the content.
type Doc struct {
	Title  string
	Fields []Field
	Body   string
}

const (
	pageW, pageH = 595.0, 842.0
	margin       = 50.0
	bodySize     = 9.5
	bodyLeading  = 12.5
	// Courier glyphs are 0.6em wide.
	bodyCols = 86 // floor((pageW - 2*margin) / (bodySize * 0.6))
)

type line struct {
	font string
	size float64
	text string
	gap  float64 // extra space before the line
}

// Render produces the PDF bytes. Output is deterministic for equal input.
func Render(d Doc) []byte {
	var lines []line
	if d.Title != "" {
		for _, l := range wrap(d.Title, 52) {
			lines = append(lines, line{"F2", 15, l, 0})
		}
	}
	for i, f := range d.Fields {
		g := 0.0
		if i == 0 {
			g = 8
		}
		val := wrap(f.Value, 80)
		if len(val) == 0 {
			val = []string{""}
		}
		for j, v := range val {
			prefix := ""
			if j == 0 {
				prefix = f.Label + ": "
			} else {
				prefix = "    "
			}
			lines = append(lines, line{"F1", 10, prefix + v, g})
			g = 0
		}
	}
	first := true
	for _, para := range strings.Split(normalize(d.Body), "\n") {
		ws := wrap(para, bodyCols)
		if len(ws) == 0 {
			ws = []string{""}
		}
		for _, w := range ws {
			g := 0.0
			if first {
				g, first = 14, false
			}
			lines = append(lines, line{"F3", bodySize, w, g})
		}
	}

	// Paginate.
	var pages [][]line
	var cur []line
	y := pageH - margin
	for _, l := range lines {
		lead := l.size * 1.3
		if l.font == "F3" {
			lead = bodyLeading
		}
		need := lead + l.gap
		if y-need < margin && len(cur) > 0 {
			pages = append(pages, cur)
			cur, y = nil, pageH-margin
			l.gap = 0
			need = lead
		}
		y -= need
		cur = append(cur, l)
	}
	if len(cur) > 0 || len(pages) == 0 {
		pages = append(pages, cur)
	}

	var out bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	nPages := len(pages)
	// 1 catalog, 2 pages, 3-5 fonts, then (page, content) pairs.
	kids := make([]string, nPages)
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 6+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), nPages))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>")
	for i, pg := range pages {
		var c bytes.Buffer
		y := pageH - margin
		for _, l := range pg {
			lead := l.size * 1.3
			if l.font == "F3" {
				lead = bodyLeading
			}
			y -= lead + l.gap
			fmt.Fprintf(&c, "BT /%s %.1f Tf %.1f %.1f Td (%s) Tj ET\n", l.font, l.size, margin, y, escape(l.text))
		}
		if nPages > 1 {
			fmt.Fprintf(&c, "BT /F1 8 Tf %.1f %.1f Td (%d / %d) Tj ET\n", pageW-margin-30, margin/2, i+1, nPages)
		}
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.0f %.0f] /Resources << /Font << /F1 3 0 R /F2 4 0 R /F3 5 0 R >> >> /Contents %d 0 R >>",
			pageW, pageH, 7+2*i))
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", c.Len(), c.String()))
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return out.Bytes()
}

func normalize(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\t", "    ")
	return strings.TrimRight(s, "\n ")
}

// wrap splits s into lines of at most n runes, breaking at spaces.
func wrap(s string, n int) []string {
	s = strings.TrimRight(s, " ")
	if s == "" {
		return nil
	}
	var out []string
	for utf8.RuneCountInString(s) > n {
		r := []rune(s)
		cut := n
		for i := n; i > n/2; i-- {
			if r[i] == ' ' {
				cut = i
				break
			}
		}
		out = append(out, strings.TrimRight(string(r[:cut]), " "))
		s = strings.TrimLeft(string(r[cut:]), " ")
	}
	if s != "" {
		out = append(out, s)
	}
	return out
}

var enc = charmap.Windows1252.NewEncoder()

// escape converts to WinAnsi and escapes PDF string syntax. Characters
// outside Windows-1252 become "?".
func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		var by byte = '?'
		if r < 0x80 {
			by = byte(r)
		} else if e, err := enc.String(string(r)); err == nil && len(e) == 1 {
			by = e[0]
		}
		switch by {
		case '(', ')', '\\':
			b.WriteByte('\\')
			b.WriteByte(by)
		default:
			if by < 0x20 {
				b.WriteByte(' ')
			} else if by >= 0x80 {
				fmt.Fprintf(&b, "\\%03o", by)
			} else {
				b.WriteByte(by)
			}
		}
	}
	return b.String()
}
