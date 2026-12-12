package pipeline

import (
	"context"
	"image"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "image/gif"  // register decoder
	_ "image/jpeg" // register decoder

	_ "golang.org/x/image/bmp" // register decoder
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff" // register decoder
	_ "golang.org/x/image/webp" // register decoder
)

// thumbnail renders the first page/frame of src. It tries vips (WebP), then
// pdftoppm/ImageMagick (PNG), then a pure-Go resize for common image
// formats. It returns the output path and extension, or "" if nothing could
// render the file.
func (p *Processor) thumbnail(ctx context.Context, log *slog.Logger, src string, k kind, work string) (string, string) {
	if k != kindPDF && k != kindImage {
		return "", ""
	}
	width := p.opts.ThumbWidth
	w := strconv.Itoa(width)

	if p.tools.Vips != "" {
		out := filepath.Join(work, "thumb.webp")
		if _, err := run(ctx, 2*time.Minute, p.tools.Vips, "thumbnail", src, out+"[Q=80]", w, "--height", strconv.Itoa(width*2)); err == nil && fileExists(out) {
			return out, ".webp"
		} else if err != nil {
			log.Debug("vips thumbnail failed", "err", err)
		}
	}
	if k == kindPDF && p.tools.PDFToPPM != "" {
		prefix := filepath.Join(work, "thumb")
		if _, err := run(ctx, 2*time.Minute, p.tools.PDFToPPM, "-png", "-f", "1", "-l", "1", "-singlefile", "-scale-to-x", w, "-scale-to-y", "-1", src, prefix); err == nil && fileExists(prefix+".png") {
			return prefix + ".png", ".png"
		} else if err != nil {
			log.Debug("pdftoppm failed", "err", err)
		}
	}
	if k == kindImage {
		if out, err := goThumbnail(src, filepath.Join(work, "thumb.png"), width, p.opts.LowResource); err == nil {
			return out, ".png"
		} else {
			log.Debug("go thumbnail failed", "err", err)
		}
	}
	if p.tools.Magick != "" {
		out := filepath.Join(work, "thumb-im.png")
		if _, err := run(ctx, 2*time.Minute, p.tools.Magick, "-density", "100", src+"[0]", "-thumbnail", w+"x", "-background", "white", "-alpha", "remove", out); err == nil && fileExists(out) {
			return out, ".png"
		} else if err != nil {
			log.Debug("imagemagick thumbnail failed", "err", err)
		}
	}
	log.Warn("no thumbnailer could render this file")
	return "", ""
}

// goThumbnail decodes a common image format and writes a resized PNG.
func goThumbnail(src, dst string, width int, fast bool) (string, error) {
	f, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return "", err
	}
	b := img.Bounds()
	if b.Dx() > width {
		h := max(b.Dy()*width/b.Dx(), 1)
		dstImg := image.NewRGBA(image.Rect(0, 0, width, h))
		var scaler draw.Scaler = draw.CatmullRom
		if fast {
			scaler = draw.ApproxBiLinear
		}
		scaler.Scale(dstImg, dstImg.Bounds(), img, b, draw.Over, nil)
		img = dstImg
	}
	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(out, img); err != nil {
		out.Close()
		return "", err
	}
	return dst, out.Close()
}
