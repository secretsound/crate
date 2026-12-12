package docops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/smart"
	"github.com/crate-docs/crate/internal/store"
)

// PIIReport lists the personal data found in a document.
type PIIReport struct {
	// Mode is "boxes" when findings carry a page and boxes (the text layer
	// has word positions) or "text" when only the extracted text was scanned.
	Mode     string             `json:"mode"`
	Findings []smart.PIIFinding `json:"findings"`
	// Redactable is true when this server can burn regions into a new version.
	Redactable bool `json:"redactable"`
}

const bboxTimeout = time.Minute

// PII scans a document for personal data. It uses pdftotext -bbox on the PDF
// rendition to place findings on pages and falls back to scanning the
// extracted text when word positions are not available.
func (s *Service) PII(ctx context.Context, id string) (*PIIReport, error) {
	d, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	rep := &PIIReport{Mode: "text", Findings: []smart.PIIFinding{}}
	if pages, ok := s.wordPages(ctx, d); ok {
		rep.Mode = "boxes"
		rep.Findings = append(rep.Findings, smart.FindPIIInWords(pages)...)
		rep.Redactable = rasterizerAvailable()
		return rep, nil
	}
	text, err := s.store.GetDocumentContent(ctx, id)
	if err != nil {
		return nil, err
	}
	rep.Findings = append(rep.Findings, smart.FindPIIInText(text)...)
	return rep, nil
}

func rasterizerAvailable() bool {
	_, err := exec.LookPath("pdftoppm")
	return err == nil
}

// wordPages returns the word boxes of the document's PDF rendition, or false
// when they cannot be produced (no pdftotext, no PDF, no text layer).
func (s *Service) wordPages(ctx context.Context, d *store.Document) ([]smart.WordPage, bool) {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return nil, false
	}
	dir, done, err := s.workDir()
	if err != nil {
		return nil, false
	}
	defer done()
	in, err := s.workingPDF(ctx, d, dir, "in.pdf")
	if err != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, bboxTimeout)
	defer cancel()
	out := filepath.Join(dir, "bbox.html")
	if err := exec.CommandContext(ctx, bin, "-bbox", in, out).Run(); err != nil {
		return nil, false
	}
	f, err := os.Open(out)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	pages, err := smart.ParseBBox(f)
	if err != nil {
		return nil, false
	}
	for _, p := range pages {
		if len(p.Words) > 0 {
			return pages, true
		}
	}
	return nil, false
}

// Redact burns black boxes over the regions and stores the result as a new
// version: affected pages are flattened to images, so the covered text is
// gone from that version (older versions are kept, as for every edit).
func (s *Service) Redact(ctx context.Context, id string, regions []pdfops.RedactRegion, userID *string) (*store.Document, error) {
	if len(regions) == 0 {
		return nil, fmt.Errorf("%w: choose at least one area to redact", ErrInvalid)
	}
	d, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	dir, done, err := s.workDir()
	if err != nil {
		return nil, err
	}
	defer done()
	in, err := s.workingPDF(ctx, d, dir, "in.pdf")
	if err != nil {
		return nil, err
	}
	out := filepath.Join(dir, "out.pdf")
	pages, err := pdfops.Redact(ctx, in, out, regions)
	if errors.Is(err, pdfops.ErrNoRasterizer) {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err != nil {
		return nil, wrapPDF(err)
	}
	reason := fmt.Sprintf("redacted %d area(s) on %d page(s)", len(regions), pages)
	if _, err := s.commitVersion(ctx, d, out, reason, userID); err != nil {
		return nil, err
	}
	return s.store.GetDocument(ctx, id)
}
