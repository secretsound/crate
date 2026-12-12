package pdfops

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
)

// RedactRegion is an area of a page to black out, as fractions of the page
// width and height measured from the top left.
type RedactRegion struct {
	Page int     `json:"page"` // 1-based
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

// Redaction limits.
const (
	redactDPI      = 150
	maxRedactPages = 200
)

// ErrNoRasterizer is returned when pdftoppm (poppler-utils) is not installed.
var ErrNoRasterizer = fmt.Errorf("redaction needs pdftoppm (poppler-utils) on the server")

// Redact writes a copy of in where every page that has regions is replaced
// by a flattened image with the regions painted solid black. Those pages
// lose their text layer entirely, so the covered text cannot be recovered
// from the file; pages without regions are copied unchanged. The count of
// redacted pages is returned.
func Redact(ctx context.Context, in, out string, regions []RedactRegion) (int, error) {
	if len(regions) == 0 {
		return 0, fmt.Errorf("%w: no regions", ErrInvalidPages)
	}
	pdftoppm, err := exec.LookPath("pdftoppm")
	if err != nil {
		return 0, ErrNoRasterizer
	}
	n, err := PageCount(ctx, in)
	if err != nil {
		return 0, err
	}
	byPage := map[int][]RedactRegion{}
	for _, r := range regions {
		if r.Page < 1 || r.Page > n {
			return 0, fmt.Errorf("%w: page %d", ErrInvalidPages, r.Page)
		}
		if !(r.W > 0 && r.H > 0 && r.X >= 0 && r.Y >= 0 && r.X < 1 && r.Y < 1) {
			return 0, fmt.Errorf("%w: region outside the page", ErrInvalidPages)
		}
		byPage[r.Page] = append(byPage[r.Page], r)
	}
	if len(byPage) > maxRedactPages {
		return 0, fmt.Errorf("%w: too many pages to redact at once (max %d)", ErrInvalidPages, maxRedactPages)
	}

	work, err := os.MkdirTemp(filepath.Dir(out), "redact-*")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(work)

	pages := make([]int, 0, len(byPage))
	for p := range byPage {
		pages = append(pages, p)
	}
	sort.Ints(pages)

	// Rasterize and paint each redacted page.
	var rasters []rasterPage
	for _, p := range pages {
		prefix := filepath.Join(work, "p"+strconv.Itoa(p))
		cmd := exec.CommandContext(ctx, pdftoppm, "-f", strconv.Itoa(p), "-l", strconv.Itoa(p), "-singlefile",
			"-r", strconv.Itoa(redactDPI), "-jpeg", "-jpegopt", "quality=90", in, prefix)
		if msg, err := cmd.CombinedOutput(); err != nil {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			return 0, fmt.Errorf("rasterize page %d: %v: %s", p, err, bytes.TrimSpace(msg))
		}
		raster, err := paintPage(prefix+".jpg", byPage[p])
		if err != nil {
			return 0, err
		}
		rasters = append(rasters, raster)
	}
	redacted := filepath.Join(work, "redacted.pdf")
	if err := writeRasterPDF(redacted, rasters); err != nil {
		return 0, err
	}
	if len(pages) == n {
		return n, os.Rename(redacted, out)
	}

	// Interleave: runs of untouched original pages and the redacted pages.
	var parts []string
	next, ri := 1, 0
	add := func(path string) { parts = append(parts, path) }
	for _, p := range pages {
		if p > next {
			part := filepath.Join(work, fmt.Sprintf("keep-%d.pdf", next))
			if err := Extract(ctx, in, part, rangePages(next, p-1)); err != nil {
				return 0, err
			}
			add(part)
		}
		// One redacted page at a time, extracted from the raster PDF.
		part := filepath.Join(work, fmt.Sprintf("red-%d.pdf", p))
		ri++
		if err := Extract(ctx, redacted, part, []int{ri}); err != nil {
			return 0, err
		}
		add(part)
		next = p + 1
	}
	if next <= n {
		part := filepath.Join(work, fmt.Sprintf("keep-%d.pdf", next))
		if err := Extract(ctx, in, part, rangePages(next, n)); err != nil {
			return 0, err
		}
		add(part)
	}
	if err := Merge(ctx, out, parts...); err != nil {
		return 0, err
	}
	return len(pages), nil
}

func rangePages(from, to int) []int {
	out := make([]int, 0, to-from+1)
	for i := from; i <= to; i++ {
		out = append(out, i)
	}
	return out
}

type rasterPage struct {
	jpeg         []byte
	pxW, pxH     int
	widthPt, hPt float64
}

// paintPage decodes a rendered page, blacks out the regions and re-encodes it.
func paintPage(path string, regions []RedactRegion) (rasterPage, error) {
	f, err := os.Open(path)
	if err != nil {
		return rasterPage{}, err
	}
	defer f.Close()
	src, err := jpeg.Decode(f)
	if err != nil {
		return rasterPage{}, fmt.Errorf("decode page image: %w", err)
	}
	b := src.Bounds()
	img := image.NewRGBA(b)
	draw.Draw(img, b, src, b.Min, draw.Src)
	w, h := float64(b.Dx()), float64(b.Dy())
	black := image.NewUniform(color.Black)
	for _, r := range regions {
		rect := image.Rect(
			b.Min.X+int(r.X*w), b.Min.Y+int(r.Y*h),
			b.Min.X+ceil(min(1, r.X+r.W)*w), b.Min.Y+ceil(min(1, r.Y+r.H)*h))
		draw.Draw(img, rect.Intersect(b), black, image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		return rasterPage{}, err
	}
	return rasterPage{jpeg: buf.Bytes(), pxW: b.Dx(), pxH: b.Dy(),
		widthPt: w * 72 / redactDPI, hPt: h * 72 / redactDPI}, nil
}

func ceil(v float64) int {
	i := int(v)
	if float64(i) < v {
		i++
	}
	return i
}

// writeRasterPDF writes a PDF with one full-page JPEG per page.
func writeRasterPDF(path string, pages []rasterPage) error {
	var buf bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	buf.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 3+3*i)
	}
	obj(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(pages), kids))
	for i, p := range pages {
		page, content, imgObj := 3+3*i, 4+3*i, 5+3*i
		_ = page
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>",
			p.widthPt, p.hPt, imgObj, content))
		stream := fmt.Sprintf("q %.2f 0 0 %.2f 0 0 cm /Im0 Do Q", p.widthPt, p.hPt)
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n",
			len(offsets), p.pxW, p.pxH, len(p.jpeg))
		buf.Write(p.jpeg)
		buf.WriteString("\nendstream\nendobj\n")
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return os.WriteFile(path, buf.Bytes(), 0o644)
}
