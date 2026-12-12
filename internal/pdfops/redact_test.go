package pdfops

import (
	"context"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func needTools(t *testing.T) {
	t.Helper()
	for _, b := range []string{"pdftoppm", "pdftotext"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skipf("%s not installed", b)
		}
	}
}

func pdfText(t *testing.T, path string, page int) string {
	t.Helper()
	out, err := exec.Command("pdftotext", "-f", itoa(page), "-l", itoa(page), "-layout", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func itoa(n int) string { return string(rune('0' + n)) }

func TestRedactRemovesTextAndKeepsOtherPages(t *testing.T) {
	needTools(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "in.pdf")
	// 60 lines per page forces three pages: secret on page 1, page 2 plain, secret on page 3.
	var lines []string
	for i := 0; i < 55; i++ {
		lines = append(lines, "filler line one")
	}
	lines[0] = "Card 4111 1111 1111 1111 on file"
	for i := 0; i < 55; i++ {
		lines = append(lines, "page two stays searchable")
	}
	for i := 0; i < 55; i++ {
		lines = append(lines, "filler line three")
	}
	lines[110] = "Contact jane@example.com today"
	if err := TextToPDF(in, strings.Join(lines, "\n")); err != nil {
		t.Fatal(err)
	}
	if n, _ := PageCount(context.Background(), in); n != 3 {
		t.Fatalf("sample has %d pages", n)
	}

	// Text-layer line 1 sits at the top margin: y = 60..73 pt of 842, the card spans x 56+5*6..56+24*6.
	regions := []RedactRegion{
		{Page: 1, X: 80.0 / 595, Y: 55.0 / 842, W: 120.0 / 595, H: 20.0 / 842},
		{Page: 3, X: 0.05, Y: 55.0 / 842, W: 0.9, H: 20.0 / 842},
	}
	out := filepath.Join(dir, "out.pdf")
	n, err := Redact(context.Background(), in, out, regions)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("redacted pages = %d", n)
	}
	if got, _ := PageCount(context.Background(), out); got != 3 {
		t.Fatalf("output has %d pages", got)
	}
	// Redacted pages are flattened: no text at all, even the unredacted filler.
	if txt := strings.TrimSpace(pdfText(t, out, 1)); txt != "" {
		t.Errorf("page 1 still has text: %q", txt)
	}
	if txt := strings.TrimSpace(pdfText(t, out, 3)); txt != "" {
		t.Errorf("page 3 still has text: %q", txt)
	}
	// The untouched page keeps its text layer.
	if txt := pdfText(t, out, 2); !strings.Contains(txt, "page two stays searchable") {
		t.Errorf("page 2 lost its text: %q", txt)
	}
	raw, _ := os.ReadFile(out)
	if strings.Contains(string(raw), "4111") {
		t.Error("the card number is still present in the file bytes")
	}

	// The painted region is solid black when rendered.
	prefix := filepath.Join(dir, "render")
	if err := exec.Command("pdftoppm", "-f", "1", "-l", "1", "-singlefile", "-r", "72", "-jpeg", out, prefix).Run(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(prefix + ".jpg")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(120, 65).RGBA()
	if r>>8 > 40 || g>>8 > 40 || b>>8 > 40 {
		t.Errorf("redacted area is not black: %d %d %d", r>>8, g>>8, b>>8)
	}
	// Outside the box stays paper white.
	r, _, _, _ = img.At(300, 400).RGBA()
	if r>>8 < 200 {
		t.Errorf("unredacted area is not white: %d", r>>8)
	}
}

func TestRedactAllPagesAndErrors(t *testing.T) {
	needTools(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "in.pdf")
	if err := TextToPDF(in, "only page 555-123-4567"); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.pdf")
	if n, err := Redact(context.Background(), in, out, []RedactRegion{{Page: 1, X: 0.1, Y: 0.05, W: 0.8, H: 0.05}}); err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
	for name, regs := range map[string][]RedactRegion{
		"empty":        nil,
		"bad page":     {{Page: 2, X: 0.1, Y: 0.1, W: 0.1, H: 0.1}},
		"zero page":    {{Page: 0, X: 0.1, Y: 0.1, W: 0.1, H: 0.1}},
		"off page":     {{Page: 1, X: 1.2, Y: 0.1, W: 0.1, H: 0.1}},
		"empty region": {{Page: 1, X: 0.1, Y: 0.1, W: 0, H: 0.1}},
	} {
		if _, err := Redact(context.Background(), in, filepath.Join(dir, "x.pdf"), regs); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}
