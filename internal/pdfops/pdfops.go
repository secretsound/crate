// Package pdfops implements page-level PDF operations (rotate, delete,
// reorder, split, merge, duplex collation, decryption) in pure Go on top of
// pdfcpu. All functions read input files and write new output files; inputs
// are never modified, so callers can keep originals untouched.
//
// Page numbers are 1-based throughout.
package pdfops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func init() {
	// Never read or write a pdfcpu config directory in $HOME.
	api.DisableConfigDir()
}

var (
	// ErrEncrypted is returned when a PDF needs a password that was not
	// supplied (or none of the supplied passwords worked).
	ErrEncrypted = errors.New("pdfops: PDF is password protected")
	// ErrInvalidPages is returned for empty or out-of-range page selections.
	ErrInvalidPages = errors.New("pdfops: invalid page selection")
)

func conf() *model.Configuration {
	c := model.NewDefaultConfiguration()
	c.ValidationMode = model.ValidationRelaxed
	return c
}

// Page describes one page of a PDF.
type Page struct {
	Number   int     `json:"number"`
	Width    float64 `json:"width"`  // points, before rotation
	Height   float64 `json:"height"` // points, before rotation
	Rotation int     `json:"rotation"`
}

// PageCount returns the number of pages in a PDF.
func PageCount(ctx context.Context, path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	n, err := api.PageCount(ctx, f, conf())
	return n, wrap(err)
}

// Pages returns the size and rotation of every page.
func Pages(ctx context.Context, path string) ([]Page, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	pctx, err := api.ReadAndValidate(ctx, f, conf())
	if err != nil {
		return nil, wrap(err)
	}
	dims, err := pctx.PageDims(ctx)
	if err != nil {
		return nil, wrap(err)
	}
	out := make([]Page, 0, pctx.PageCount)
	for i := 1; i <= pctx.PageCount; i++ {
		p := Page{Number: i}
		if i-1 < len(dims) {
			p.Width, p.Height = dims[i-1].Width, dims[i-1].Height
		}
		if _, _, inh, err := pctx.PageDict(ctx, i, false); err == nil && inh != nil {
			p.Rotation = ((inh.Rotate % 360) + 360) % 360
		}
		if p.Rotation == 90 || p.Rotation == 270 {
			// PageDims reports the displayed (rotated) size.
			p.Width, p.Height = p.Height, p.Width
		}
		out = append(out, p)
	}
	return out, nil
}

// IsEncrypted reports whether a PDF is encrypted with a user password, i.e.
// cannot be opened without one.
func IsEncrypted(ctx context.Context, path string) bool {
	_, err := PageCount(ctx, path)
	return errors.Is(err, ErrEncrypted)
}

// PageEdit is one page of an edited document: which source page to take and
// how much extra clockwise rotation (a multiple of 90) to apply.
type PageEdit struct {
	Source int `json:"source"`
	Rotate int `json:"rotate,omitempty"`
}

// Edit writes a new PDF made of the given source pages, in order, each with
// optional extra rotation. It covers reorder, delete (omit pages), rotate,
// duplicate and extract in a single pass.
func Edit(ctx context.Context, in, out string, pages []PageEdit) error {
	n, err := PageCount(ctx, in)
	if err != nil {
		return err
	}
	if len(pages) == 0 {
		return fmt.Errorf("%w: no pages left", ErrInvalidPages)
	}
	order := make([]int, len(pages))
	for i, p := range pages {
		if p.Source < 1 || p.Source > n {
			return fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPages, p.Source, n)
		}
		if p.Rotate%90 != 0 {
			return fmt.Errorf("%w: rotation must be a multiple of 90", ErrInvalidPages)
		}
		order[i] = p.Source
	}
	tmp := out + ".collect.pdf"
	defer os.Remove(tmp)
	if err := wrap(api.CollectFile(ctx, in, tmp, selection(order), conf())); err != nil {
		return err
	}
	byRot := map[int][]int{}
	for i, p := range pages {
		r := ((p.Rotate % 360) + 360) % 360
		if r != 0 {
			byRot[r] = append(byRot[r], i+1)
		}
	}
	cur := tmp
	for _, r := range []int{90, 180, 270} {
		sel := byRot[r]
		if len(sel) == 0 {
			continue
		}
		next := fmt.Sprintf("%s.rot%d.pdf", out, r)
		defer os.Remove(next)
		if err := wrap(api.RotateFile(ctx, cur, next, r, selection(sel), conf())); err != nil {
			return err
		}
		cur = next
	}
	return os.Rename(cur, out)
}

// Rotate rotates the given pages (all pages when nil) clockwise by degrees.
func Rotate(ctx context.Context, in, out string, degrees int, pages []int) error {
	if degrees%90 != 0 {
		return fmt.Errorf("%w: rotation must be a multiple of 90", ErrInvalidPages)
	}
	return wrap(api.RotateFile(ctx, in, out, degrees, selection(pages), conf()))
}

// Delete removes the given pages.
func Delete(ctx context.Context, in, out string, pages []int) error {
	n, err := PageCount(ctx, in)
	if err != nil {
		return err
	}
	drop := map[int]bool{}
	for _, p := range pages {
		drop[p] = true
	}
	var keep []PageEdit
	for i := 1; i <= n; i++ {
		if !drop[i] {
			keep = append(keep, PageEdit{Source: i})
		}
	}
	return Edit(ctx, in, out, keep)
}

// Reorder writes the pages in the given order. Pages not listed are dropped,
// so Reorder doubles as Extract.
func Reorder(ctx context.Context, in, out string, order []int) error {
	edits := make([]PageEdit, len(order))
	for i, p := range order {
		edits[i] = PageEdit{Source: p}
	}
	return Edit(ctx, in, out, edits)
}

// Extract writes only the given pages (in the given order) to out.
func Extract(ctx context.Context, in, out string, pages []int) error {
	return Reorder(ctx, in, out, pages)
}

// Split cuts a PDF into consecutive parts. starts lists the first page of
// every part after the first (e.g. [3, 5] on a 6-page file yields pages 1-2,
// 3-4 and 5-6). Output files are written to outDir and returned in order.
func Split(ctx context.Context, in, outDir string, starts []int) ([]string, error) {
	n, err := PageCount(ctx, in)
	if err != nil {
		return nil, err
	}
	ranges, err := SplitRanges(n, starts)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ranges))
	for i, r := range ranges {
		pages := make([]int, 0, r[1]-r[0]+1)
		for p := r[0]; p <= r[1]; p++ {
			pages = append(pages, p)
		}
		dst := filepath.Join(outDir, fmt.Sprintf("part-%03d.pdf", i+1))
		if err := Extract(ctx, in, dst, pages); err != nil {
			return nil, err
		}
		out = append(out, dst)
	}
	return out, nil
}

// SplitRanges converts split points into inclusive [from, to] page ranges.
func SplitRanges(pageCount int, starts []int) ([][2]int, error) {
	if pageCount < 1 {
		return nil, fmt.Errorf("%w: empty document", ErrInvalidPages)
	}
	prev := 1
	var out [][2]int
	seen := map[int]bool{}
	for _, s := range sortedUnique(starts) {
		if s <= 1 || s > pageCount {
			return nil, fmt.Errorf("%w: split point %d out of range 2-%d", ErrInvalidPages, s, pageCount)
		}
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, [2]int{prev, s - 1})
		prev = s
	}
	return append(out, [2]int{prev, pageCount}), nil
}

// Merge concatenates PDFs in order into out.
func Merge(ctx context.Context, out string, ins ...string) error {
	if len(ins) == 0 {
		return fmt.Errorf("%w: nothing to merge", ErrInvalidPages)
	}
	if len(ins) == 1 {
		return Edit(ctx, ins[0], out, allPages(ctx, ins[0]))
	}
	return wrap(api.MergeCreateFile(ctx, ins, out, false, conf()))
}

// CollateOrder returns the interleaved page order for a merged file whose
// first nFront pages are fronts and next nBack pages are backs scanned in
// reverse (the usual result of flipping a stack in a single-sided feeder).
// Extra pages on either side are appended at the end.
func CollateOrder(nFront, nBack int) []int {
	order := make([]int, 0, nFront+nBack)
	for i := 0; i < max(nFront, nBack); i++ {
		if i < nFront {
			order = append(order, i+1)
		}
		if i < nBack {
			order = append(order, nFront+nBack-i)
		}
	}
	return order
}

// Collate interleaves front pages with reversed back pages (manual duplex).
func Collate(ctx context.Context, front, back, out string) error {
	nf, err := PageCount(ctx, front)
	if err != nil {
		return err
	}
	nb, err := PageCount(ctx, back)
	if err != nil {
		return err
	}
	merged := out + ".merged.pdf"
	defer os.Remove(merged)
	if err := Merge(ctx, merged, front, back); err != nil {
		return err
	}
	return Reorder(ctx, merged, out, CollateOrder(nf, nb))
}

// Decrypt tries each password (and the empty password) and writes an
// unencrypted copy to out. It returns the index of the password that worked
// (-1 for the empty password), or ErrEncrypted.
func Decrypt(ctx context.Context, in, out string, passwords []string) (int, error) {
	try := append([]string{""}, passwords...)
	var last error
	for i, pw := range try {
		c := conf()
		c.UserPW, c.OwnerPW = pw, pw
		err := api.DecryptFile(ctx, in, out, c)
		if err == nil {
			return i - 1, nil
		}
		last = err
		if !isPasswordErr(err) && !strings.Contains(err.Error(), "not encrypted") {
			return 0, wrap(err)
		}
		if strings.Contains(err.Error(), "not encrypted") {
			return -1, copyFile(in, out)
		}
	}
	_ = os.Remove(out)
	return 0, fmt.Errorf("%w: %v", ErrEncrypted, last)
}

func allPages(ctx context.Context, path string) []PageEdit {
	n, _ := PageCount(ctx, path)
	out := make([]PageEdit, n)
	for i := range out {
		out[i] = PageEdit{Source: i + 1}
	}
	return out
}

func selection(pages []int) []string {
	if len(pages) == 0 {
		return nil
	}
	parts := make([]string, len(pages))
	for i, p := range pages {
		parts[i] = strconv.Itoa(p)
	}
	return parts
}

func sortedUnique(xs []int) []int {
	out := append([]int(nil), xs...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func isPasswordErr(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "password") || strings.Contains(m, "encrypt") || strings.Contains(m, "decrypt")
}

func wrap(err error) error {
	if err == nil {
		return nil
	}
	if isPasswordErr(err) && !strings.Contains(strings.ToLower(err.Error()), "not encrypted") {
		return fmt.Errorf("%w: %v", ErrEncrypted, err)
	}
	return err
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}
