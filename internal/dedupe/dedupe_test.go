package dedupe

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func pattern(w, h int, shift int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := uint8((x*255/w + y*60/h + shift) % 256)
			if (x/(w/8)+y/(h/8))%2 == 0 {
				v /= 2
			}
			img.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	return img
}

func TestDHash(t *testing.T) {
	a := DHash(pattern(400, 520, 0))
	scaled := DHash(pattern(200, 260, 0))
	other := DHash(pattern(400, 520, 128))
	if d := Distance(a, scaled); d > DHashThreshold {
		t.Fatalf("scaled distance = %d", d)
	}
	if d := Distance(a, other); d <= DHashThreshold {
		t.Fatalf("different image distance = %d, want > %d", d, DHashThreshold)
	}
}

func TestSimHash(t *testing.T) {
	base := strings.Repeat("Your monthly electricity statement for account 12345 shows a balance due of 84.20 by the end of the month. ", 5) +
		"Thank you for being a valued customer of Acme Power and Light. Usage this period was higher than last year."
	edited := strings.Replace(base, "84.20", "84.25", 1)
	other := strings.Repeat("Lease agreement between landlord and tenant for the apartment at 42 Main Street, effective January first. ", 6)
	if d := Distance(SimHash(base), SimHash(edited)); d > SimHashThreshold {
		t.Fatalf("edited distance = %d", d)
	}
	if d := Distance(SimHash(base), SimHash(other)); d <= SimHashThreshold {
		t.Fatalf("unrelated distance = %d", d)
	}
	if SimHash("") != 0 {
		t.Fatal("empty text should hash to 0")
	}
}

func TestBlankPage(t *testing.T) {
	white := image.NewGray(image.Rect(0, 0, 100, 140))
	for i := range white.Pix {
		white.Pix[i] = 250
	}
	white.Pix[500] = 0 // a speck of dust
	if !IsBlankPage(0, white) {
		t.Fatalf("white page not blank (variance %f)", Variance(white))
	}
	if IsBlankPage(0, pattern(100, 140, 0)) {
		t.Fatal("pattern reported blank")
	}
	if IsBlankPage(500, white) {
		t.Fatal("page with text reported blank")
	}
}
