package pipeline

import (
	"context"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/dedupe"
	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/store"
)

// pageThumbWidth is the long-side size of per-page thumbnails used by the
// page strip and editor.
const pageThumbWidth = 200

// maxPageThumbs bounds per-page rendering for very long documents.
const maxPageThumbs = 500

// PageThumbnailKey returns the storage key of a page thumbnail.
func PageThumbnailKey(docID string, page int) string {
	return fmt.Sprintf("pages/%s/%d.png", docID, page)
}

// splitPages splits pdftotext output into per-page text (pages are
// separated by form feeds).
func splitPages(raw string, n int) []string {
	parts := strings.Split(raw, "\f")
	out := make([]string, n)
	for i := range out {
		if i < len(parts) {
			out[i] = normalizeText(parts[i])
		}
	}
	return out
}

// buildPages computes the page model of a document. pdfPath is the PDF
// rendition (archive or source) when there is one; imgPath is set for
// image documents without a PDF. The returned image is page 1's thumbnail,
// decoded, for fingerprinting.
func (p *Processor) buildPages(ctx context.Context, log *slog.Logger, docID, pdfPath, imgPath, fullText, work string) ([]store.Page, image.Image) {
	switch {
	case pdfPath != "":
		info, err := pdfops.Pages(ctx, pdfPath)
		if err != nil || len(info) == 0 {
			log.Debug("page info unavailable", "err", err)
			return nil, nil
		}
		raw := p.pdfRawText(ctx, pdfPath)
		texts := splitPages(raw, len(info))
		thumbs := p.renderPageThumbs(ctx, log, pdfPath, len(info), work)
		pages := make([]store.Page, len(info))
		var first image.Image
		for i, pi := range info {
			w, h := pi.Width, pi.Height
			pg := store.Page{Number: i + 1, Width: &w, Height: &h, Rotation: pi.Rotation, Content: texts[i]}
			if t := thumbs[i+1]; t != "" {
				// Decode before PutFile, which may move the file.
				if img := decodeFile(t); img != nil {
					pg.Blank = dedupe.IsBlankPage(len(strings.TrimSpace(texts[i])), img)
					if i == 0 {
						first = img
					}
				}
				key := PageThumbnailKey(docID, i+1)
				if err := p.storage.PutFile(ctx, key, t); err == nil {
					pg.ThumbnailKey = &key
				}
			}
			pages[i] = pg
		}
		return pages, first
	case imgPath != "":
		img := decodeFile(imgPath)
		pg := store.Page{Number: 1, Content: fullText}
		if img != nil {
			b := img.Bounds()
			w, h := float64(b.Dx()), float64(b.Dy())
			pg.Width, pg.Height = &w, &h
		}
		out := filepath.Join(work, "page-1.png")
		if _, err := goThumbnail(imgPath, out, pageThumbWidth, true); err == nil {
			key := PageThumbnailKey(docID, 1)
			if err := p.storage.PutFile(ctx, key, out); err == nil {
				pg.ThumbnailKey = &key
			}
		}
		return []store.Page{pg}, img
	}
	return nil, nil
}

func (p *Processor) pdfRawText(ctx context.Context, path string) string {
	if p.tools.PDFToText == "" {
		return ""
	}
	out, err := run(ctx, 3*time.Minute, p.tools.PDFToText, "-enc", "UTF-8", "-q", path, "-")
	if err != nil {
		return ""
	}
	return string(out)
}

// renderPageThumbs renders small PNGs for each page, keyed by page number.
func (p *Processor) renderPageThumbs(ctx context.Context, log *slog.Logger, pdfPath string, n int, work string) map[int]string {
	out := map[int]string{}
	last := min(n, maxPageThumbs)
	dir := filepath.Join(work, "pages")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return out
	}
	if p.tools.PDFToPPM != "" {
		prefix := filepath.Join(dir, "p")
		if _, err := run(ctx, 5*time.Minute, p.tools.PDFToPPM, "-png", "-f", "1", "-l", strconv.Itoa(last),
			"-scale-to", strconv.Itoa(pageThumbWidth), pdfPath, prefix); err == nil {
			entries, _ := os.ReadDir(dir)
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), "p-") && strings.HasSuffix(e.Name(), ".png") {
					names = append(names, e.Name())
				}
			}
			sort.Strings(names)
			for _, name := range names {
				num, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "p-"), ".png"))
				if err == nil {
					out[num] = filepath.Join(dir, name)
				}
			}
			return out
		} else {
			log.Debug("pdftoppm page thumbnails failed", "err", err)
		}
	}
	if p.tools.Magick != "" {
		for i := 1; i <= min(last, 100); i++ {
			dst := filepath.Join(dir, fmt.Sprintf("m-%d.png", i))
			if _, err := run(ctx, time.Minute, p.tools.Magick, "-density", "40", fmt.Sprintf("%s[%d]", pdfPath, i-1),
				"-thumbnail", fmt.Sprintf("%dx%d", pageThumbWidth, pageThumbWidth), "-background", "white", "-alpha", "remove", dst); err == nil && fileExists(dst) {
				out[i] = dst
			}
		}
	}
	return out
}

func decodeFile(path string) image.Image {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	return img
}

// fingerprint stores similarity hashes and flags a likely near-duplicate.
func (p *Processor) fingerprint(ctx context.Context, log *slog.Logger, doc *store.Document, first image.Image, content string) {
	fp := store.Fingerprint{DocumentID: doc.ID, TextLen: len(content)}
	if first != nil {
		h := dedupe.DHash(first)
		fp.DHash = &h
	}
	if len(content) >= dedupe.MinTextLen {
		h := dedupe.SimHash(content)
		fp.SimHash = &h
	}
	if fp.DHash == nil && fp.SimHash == nil {
		return
	}
	if err := p.store.SaveFingerprint(ctx, fp); err != nil {
		log.Warn("save fingerprint", "err", err)
		return
	}
	others, err := p.store.ListFingerprints(ctx, doc.ID)
	if err != nil {
		return
	}
	best, bestScore := "", 1<<30
	for _, o := range others {
		score, ok := duplicateScore(fp, o)
		if ok && score < bestScore {
			best, bestScore = o.DocumentID, score
		}
	}
	var of *string
	if best != "" {
		of = &best
	}
	if (of == nil) != (doc.PossibleDuplicateOf == nil) || (of != nil && *of != *doc.PossibleDuplicateOf) {
		_ = p.store.SetPossibleDuplicate(ctx, doc.ID, of)
	}
}

// duplicateScore decides whether two fingerprints are near-duplicates and
// returns a distance for ranking. Text documents need both a close image
// and close wording, so monthly statements from the same template are not
// flagged; text-less documents (photos) rely on the image alone.
func duplicateScore(a, b store.Fingerprint) (int, bool) {
	textual := a.SimHash != nil && b.SimHash != nil
	switch {
	case textual:
		ds := dedupe.Distance(*a.SimHash, *b.SimHash)
		if ds > dedupe.SimHashThreshold {
			return 0, false
		}
		if a.DHash != nil && b.DHash != nil {
			dd := dedupe.Distance(*a.DHash, *b.DHash)
			if dd > dedupe.DHashThreshold {
				return 0, false
			}
			return ds + dd, true
		}
		return ds * 2, ds <= dedupe.SimHashThreshold/2
	case a.DHash != nil && b.DHash != nil && a.SimHash == nil && b.SimHash == nil:
		dd := dedupe.Distance(*a.DHash, *b.DHash)
		return dd * 2, dd <= dedupe.DHashThreshold-2
	}
	return 0, false
}
