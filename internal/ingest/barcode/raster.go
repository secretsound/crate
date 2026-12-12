package barcode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrNoRaster means the file could not be turned into images, usually
// because pdftoppm is not installed. Callers should keep the document and
// skip barcode detection.
var ErrNoRaster = errors.New("barcode rasterizer unavailable")

func (p *Processor) rasterize(ctx context.Context, path, mime string) ([]string, error) {
	if p.raster != nil {
		return p.raster(ctx, path, mime)
	}
	if mime != "application/pdf" && !strings.HasPrefix(mime, "image/") {
		return nil, ErrNoRaster
	}
	if strings.HasPrefix(mime, "image/") {
		return []string{path}, nil
	}
	if p.pdfToPPM == "" {
		return nil, ErrNoRaster
	}
	dir, err := os.MkdirTemp(p.tmpDir(), "barcode-*")
	if err != nil {
		return nil, err
	}
	prefix := filepath.Join(dir, "page")
	cmd := exec.CommandContext(ctx, p.pdfToPPM, "-png", "-r", "120", path, prefix)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if msg == "" {
			return nil, fmt.Errorf("pdftoppm: %w", err)
		}
		return nil, fmt.Errorf("pdftoppm: %s", msg)
	}
	matches, err := filepath.Glob(prefix + "-*.png")
	if err != nil {
		return nil, err
	}
	sort.Slice(matches, func(i, j int) bool { return pageNum(matches[i]) < pageNum(matches[j]) })
	if len(matches) == 0 {
		return nil, fmt.Errorf("pdftoppm produced no pages")
	}
	return matches, nil
}

func pageNum(name string) int {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	i := strings.LastIndex(base, "-")
	if i < 0 {
		return 0
	}
	n, _ := strconv.Atoi(base[i+1:])
	return n
}

func (p *Processor) tmpDir() string {
	if p.ing != nil && p.ing.TmpDir() != "" {
		return p.ing.TmpDir()
	}
	return os.TempDir()
}
