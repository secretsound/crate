package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/pdfops"
)

// officeTypes are converted to PDF with LibreOffice when it is installed.
var officeTypes = map[string]bool{
	"application/msword": true,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   true,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         true,
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": true,
	"application/vnd.ms-excel":                        true,
	"application/vnd.ms-powerpoint":                   true,
	"application/vnd.oasis.opendocument.text":         true,
	"application/vnd.oasis.opendocument.spreadsheet":  true,
	"application/vnd.oasis.opendocument.presentation": true,
	"application/rtf":                                 true,
	"text/rtf":                                        true,
}

// IsOfficeType reports whether mime is an Office/ODF document.
func IsOfficeType(mime string) bool { return officeTypes[mime] }

func isHEIC(mime string) bool { return mime == "image/heic" || mime == "image/heif" }

// conversion is the result of turning an original into something the rest
// of the pipeline can handle.
type conversion struct {
	path string // file to process
	kind kind
	// pdf is a PDF rendition to use as the archive copy when OCR does not
	// produce one (converted formats, decrypted PDFs).
	pdf  string
	note string // human-readable log line
	// text is the transcript of a voice memo.
	text string
}

// convert normalizes the source file: decrypts password-protected PDFs and
// turns HEIC, TIFF, plain text/Markdown and Office files into PDFs. Missing
// tools degrade gracefully: the original is processed as before.
func (p *Processor) convert(ctx context.Context, log *slog.Logger, src, mime, filename, work string) conversion {
	c := conversion{path: src, kind: kindOf(mime)}
	switch {
	case mime == "application/pdf":
		if !pdfops.IsEncrypted(ctx, src) {
			return c
		}
		var pws []string
		if p.opts.Passwords != nil {
			pws = p.opts.Passwords(ctx)
		}
		out := filepath.Join(work, "decrypted.pdf")
		if _, err := pdfops.Decrypt(ctx, src, out, pws); err != nil {
			c.note = "PDF is password protected and none of the saved passwords worked"
			log.Warn("could not unlock PDF", "err", err)
			return c
		}
		c.path, c.pdf, c.note = out, out, "unlocked password-protected PDF"
	case isHEIC(mime):
		jpg := filepath.Join(work, "converted.jpg")
		if err := p.heicToJPEG(ctx, src, jpg); err != nil {
			c.note = "HEIC conversion unavailable: " + err.Error()
			log.Warn("heic conversion failed", "err", err)
			return c
		}
		out := filepath.Join(work, "converted.pdf")
		if err := pdfops.ImagesToPDF(ctx, out, jpg); err != nil {
			c.path, c.kind = jpg, kindImage
			return c
		}
		c.path, c.kind, c.pdf, c.note = out, kindPDF, out, "converted HEIC photo to PDF"
	case mime == "image/tiff":
		out := filepath.Join(work, "converted.pdf")
		if err := p.tiffToPDF(ctx, src, out); err != nil {
			log.Warn("tiff conversion failed", "err", err)
			return c
		}
		c.path, c.kind, c.pdf, c.note = out, kindPDF, out, "converted TIFF to PDF"
	case mime == "text/html":
		return p.htmlToPDF(ctx, log, src, filename, work, c)
	case c.kind == kindText:
		out := filepath.Join(work, "converted.pdf")
		if err := pdfops.TextToPDF(out, readTextFile(src)); err != nil {
			log.Warn("text to PDF failed", "err", err)
			return c
		}
		c.pdf, c.note = out, "rendered text as PDF"
	case officeTypes[mime]:
		if p.tools.Soffice == "" {
			c.note = "Office conversion needs LibreOffice (use the :full image)"
			return c
		}
		out, err := p.officeToPDF(ctx, src, filename, work)
		if err != nil {
			c.note = "Office conversion failed: " + err.Error()
			log.Warn("office conversion failed", "err", err)
			return c
		}
		c.path, c.kind, c.pdf, c.note = out, kindPDF, out, "converted Office document to PDF"
	}
	return c
}

// htmlToPDF renders a saved web page (the web clipper's snapshots). With
// LibreOffice the page keeps its layout; without it the readable text is
// rendered as a plain PDF so the clip is still searchable and previewable.
func (p *Processor) htmlToPDF(ctx context.Context, log *slog.Logger, src, filename, work string, c conversion) conversion {
	if p.tools.Soffice != "" {
		out, err := p.officeToPDF(ctx, src, "page.html", work)
		if err == nil {
			c.path, c.kind, c.pdf, c.note = out, kindPDF, out, "converted web page to PDF"
			return c
		}
		log.Warn("html conversion failed, using plain text", "err", err)
	}
	text := htmlText(readTextFile(src))
	txt := filepath.Join(work, "page.txt")
	if err := os.WriteFile(txt, []byte(text), 0o600); err != nil {
		return c
	}
	c.path = txt
	out := filepath.Join(work, "converted.pdf")
	if err := pdfops.TextToPDF(out, text); err != nil {
		log.Warn("text to PDF failed", "err", err)
		return c
	}
	c.pdf, c.note = out, "rendered web page text as PDF (install LibreOffice for full layout)"
	return c
}

func (p *Processor) heicToJPEG(ctx context.Context, src, out string) error {
	type attempt struct {
		tool string
		args []string
	}
	var tries []attempt
	if p.tools.HeifConvert != "" {
		tries = append(tries, attempt{p.tools.HeifConvert, []string{"-q", "90", src, out}})
	}
	if p.tools.Vips != "" {
		tries = append(tries, attempt{p.tools.Vips, []string{"copy", src, out + "[Q=90]"}})
	}
	if p.tools.Magick != "" {
		tries = append(tries, attempt{p.tools.Magick, []string{src + "[0]", "-auto-orient", "-quality", "90", out}})
	}
	if len(tries) == 0 {
		return errors.New("install libheif (heif-convert), libvips or ImageMagick")
	}
	var last error
	for _, t := range tries {
		_ = os.Remove(out)
		if _, err := run(ctx, 2*time.Minute, t.tool, t.args...); err == nil && fileExists(out) {
			return nil
		} else if err != nil {
			last = err
		}
	}
	if last == nil {
		last = errors.New("no output")
	}
	return last
}

func (p *Processor) tiffToPDF(ctx context.Context, src, out string) error {
	// ImageMagick handles every page of a multi-page TIFF; pdfcpu is the
	// pure-Go fallback.
	if p.tools.Magick != "" {
		if _, err := run(ctx, 5*time.Minute, p.tools.Magick, src, "-compress", "jpeg", "-quality", "85", out); err == nil && fileExists(out) {
			return nil
		}
	}
	return pdfops.ImagesToPDF(ctx, out, src)
}

func (p *Processor) officeToPDF(ctx context.Context, src, filename, work string) (string, error) {
	// soffice derives the output name from the input name, so give the input
	// a recognizable name and a private profile dir (parallel-safe).
	in := filepath.Join(work, "office-input"+officeExt(filename))
	if err := os.Link(src, in); err != nil {
		b, err := os.ReadFile(src)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(in, b, 0o644); err != nil {
			return "", err
		}
	}
	profile := "file://" + filepath.Join(work, "lo-profile")
	if _, err := run(ctx, 5*time.Minute, p.tools.Soffice, "-env:UserInstallation="+profile, "--headless", "--norestore",
		"--convert-to", "pdf", "--outdir", work, in); err != nil {
		return "", err
	}
	out := strings.TrimSuffix(in, filepath.Ext(in)) + ".pdf"
	if !fileExists(out) {
		return "", fmt.Errorf("soffice produced no PDF")
	}
	return out, nil
}

func officeExt(path string) string {
	if e := filepath.Ext(path); e != "" && len(e) <= 6 {
		return e
	}
	return ""
}
