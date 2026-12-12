// Package dedupe computes similarity fingerprints for near-duplicate
// detection: a difference hash (dHash) of a page image and a SimHash of the
// extracted text. Both are 64-bit and compared by Hamming distance.
package dedupe

import (
	"hash/fnv"
	"image"
	"math"
	"math/bits"
	"strings"
	"unicode"
)

// Thresholds below which two fingerprints are considered near-duplicates.
const (
	DHashThreshold   = 6 // of 64 bits
	SimHashThreshold = 4 // of 64 bits
	// MinTextLen is the minimum text length for SimHash to be meaningful.
	MinTextLen = 200
)

// DHash returns the 64-bit difference hash of img: the image is reduced to
// 9x8 grayscale and each bit records whether a pixel is brighter than its
// right neighbour. It is robust to scaling, compression and small edits.
func DHash(img image.Image) uint64 {
	g := reduce(img, 9, 8)
	var h uint64
	for y := range 8 {
		for x := range 8 {
			if g[y*9+x] > g[y*9+x+1] {
				h |= 1 << (y*8 + x)
			}
		}
	}
	return h
}

// reduce averages img into a w x h grid of luminance values, sampling at
// most 16x16 points per cell so large scans stay cheap.
func reduce(img image.Image, w, h int) []float64 {
	b := img.Bounds()
	out := make([]float64, w*h)
	if b.Dx() == 0 || b.Dy() == 0 {
		return out
	}
	for cy := range h {
		y0, y1 := b.Min.Y+cy*b.Dy()/h, b.Min.Y+(cy+1)*b.Dy()/h
		for cx := range w {
			x0, x1 := b.Min.X+cx*b.Dx()/w, b.Min.X+(cx+1)*b.Dx()/w
			sy, sx := max(1, (y1-y0)/16), max(1, (x1-x0)/16)
			var sum float64
			var n int
			for y := y0; y < max(y1, y0+1); y += sy {
				for x := x0; x < max(x1, x0+1); x += sx {
					r, g, bb, _ := img.At(x, y).RGBA()
					sum += (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bb)) / 65535
					n++
				}
			}
			out[cy*w+cx] = sum / float64(n)
		}
	}
	return out
}

// Distance is the Hamming distance between two hashes.
func Distance(a, b uint64) int { return bits.OnesCount64(a ^ b) }

// SimHash returns a 64-bit SimHash of text built from word 3-shingles, so
// that documents sharing most of their wording get close hashes.
func SimHash(text string) uint64 {
	words := tokens(text)
	if len(words) == 0 {
		return 0
	}
	var v [64]int
	add := func(s string) {
		h := fnv.New64a()
		_, _ = h.Write([]byte(s))
		x := h.Sum64()
		for i := range 64 {
			if x&(1<<i) != 0 {
				v[i]++
			} else {
				v[i]--
			}
		}
	}
	if len(words) < 3 {
		for _, w := range words {
			add(w)
		}
	} else {
		for i := 0; i+3 <= len(words); i++ {
			add(words[i] + " " + words[i+1] + " " + words[i+2])
		}
	}
	var out uint64
	for i := range 64 {
		if v[i] > 0 {
			out |= 1 << i
		}
	}
	return out
}

func tokens(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Variance returns the luminance variance (0-1 scale squared) of img on a
// downsampled grid. Near-zero variance indicates a blank page.
func Variance(img image.Image) float64 {
	g := reduce(img, 32, 32)
	var sum, sq float64
	for _, f := range g {
		sum += f
		sq += f * f
	}
	mean := sum / float64(len(g))
	return math.Max(0, sq/float64(len(g))-mean*mean)
}

// IsBlankPage combines text length and image variance: a page with almost
// no text and a nearly uniform image is likely a separator or blank back.
func IsBlankPage(textLen int, img image.Image) bool {
	if textLen > 20 {
		return false
	}
	if img == nil {
		return false
	}
	return Variance(img) < 0.002
}
