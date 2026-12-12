package pipeline

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Tools records which optional external binaries are available. Every tool
// is optional; missing ones degrade features instead of failing ingestion.
type Tools struct {
	PDFToText string
	PDFInfo   string
	PDFToPPM  string
	OCRmyPDF  string
	Tesseract string
	Vips      string
	Magick    string // "magick" (IM7) or "convert" (IM6)
	// HeifConvert (libheif) converts iPhone HEIC photos.
	HeifConvert string
	// Soffice (LibreOffice) converts Office documents; shipped in :full.
	Soffice string
}

// DetectTools looks up optional binaries on PATH.
func DetectTools() Tools {
	look := func(names ...string) string {
		for _, n := range names {
			if p, err := exec.LookPath(n); err == nil {
				return p
			}
		}
		return ""
	}
	return Tools{
		PDFToText: look("pdftotext"),
		PDFInfo:   look("pdfinfo"),
		PDFToPPM:  look("pdftoppm"),
		OCRmyPDF:  look("ocrmypdf"),
		Tesseract: look("tesseract"),
		Vips:      look("vips"),
		Magick:    look("magick", "convert"),

		HeifConvert: look("heif-convert", "heif-dec"),
		Soffice:     look("soffice", "libreoffice"),
	}
}

// OCRAvailable reports whether archive-PDF OCR is possible.
func (t Tools) OCRAvailable() bool { return t.OCRmyPDF != "" }

// ThumbnailerAvailable reports whether PDF thumbnails can be rendered.
// (Image thumbnails always work via the Go fallback.)
func (t Tools) ThumbnailerAvailable() bool {
	return t.Vips != "" || t.PDFToPPM != "" || t.Magick != ""
}

// Missing lists absent tools whose absence actually degrades a feature,
// for a startup warning.
func (t Tools) Missing() []string {
	var out []string
	if t.PDFToText == "" {
		out = append(out, "pdftotext (PDF text extraction)")
	}
	if t.OCRmyPDF == "" {
		out = append(out, "ocrmypdf (OCR and archive PDF/A)")
	}
	if !t.ThumbnailerAvailable() {
		out = append(out, "vips/pdftoppm/imagemagick (PDF thumbnails)")
	}
	return out
}

// run executes a command with a timeout, returning stdout. On failure the
// error includes the tail of stderr.
func run(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 500 {
			msg = "…" + msg[len(msg)-500:]
		}
		if ctx.Err() == context.DeadlineExceeded {
			return stdout.Bytes(), fmt.Errorf("%s timed out after %s", name, timeout)
		}
		return stdout.Bytes(), &ExecError{Tool: name, Err: err, Stderr: msg}
	}
	return stdout.Bytes(), nil
}

// ExecError is a failed external command.
type ExecError struct {
	Tool   string
	Err    error
	Stderr string
}

func (e *ExecError) Error() string {
	if e.Stderr != "" {
		return fmt.Sprintf("%s: %v: %s", e.Tool, e.Err, e.Stderr)
	}
	return fmt.Sprintf("%s: %v", e.Tool, e.Err)
}

func (e *ExecError) Unwrap() error { return e.Err }

// ExitCode returns the process exit code, or -1.
func (e *ExecError) ExitCode() int {
	if ee, ok := e.Err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	return -1
}
