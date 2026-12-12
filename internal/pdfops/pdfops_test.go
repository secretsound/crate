package pdfops

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// makePDF builds an n-page PDF where page i is (100+10*i) points wide, so
// tests can identify pages after reordering by their width.
func makePDF(t *testing.T, dir, name string, n, offset int) string {
	t.Helper()
	var imgs []string
	for i := 1; i <= n; i++ {
		w := 100 + 10*(i+offset)
		img := image.NewRGBA(image.Rect(0, 0, w, 50))
		for x := range w {
			img.Set(x, 10, color.Black)
		}
		p := filepath.Join(dir, fmt.Sprintf("%s-%d.png", name, i))
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
		imgs = append(imgs, p)
	}
	out := filepath.Join(dir, name+".pdf")
	if err := ImagesToPDF(context.Background(), out, imgs...); err != nil {
		t.Fatal(err)
	}
	return out
}

// ids maps page widths back to the source page numbers used in makePDF.
func ids(t *testing.T, path string, offset int) []int {
	t.Helper()
	pages, err := Pages(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]int, len(pages))
	for i, p := range pages {
		out[i] = int(p.Width+0.5-100)/10 - offset
	}
	return out
}

func TestEditReorderDeleteRotate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := makePDF(t, dir, "src", 5, 0)
	if n, err := PageCount(ctx, src); err != nil || n != 5 {
		t.Fatalf("PageCount = %d, %v", n, err)
	}
	if got := ids(t, src, 0); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5}) {
		t.Fatalf("source pages = %v", got)
	}

	out := filepath.Join(dir, "edit.pdf")
	if err := Edit(ctx, src, out, []PageEdit{{Source: 3}, {Source: 1, Rotate: 90}, {Source: 5, Rotate: -90}}); err != nil {
		t.Fatal(err)
	}
	if got := ids(t, out, 0); !reflect.DeepEqual(got, []int{3, 1, 5}) {
		t.Fatalf("edited order = %v", got)
	}
	pages, _ := Pages(ctx, out)
	if pages[0].Rotation != 0 || pages[1].Rotation != 90 || pages[2].Rotation != 270 {
		t.Fatalf("rotations = %+v", pages)
	}

	del := filepath.Join(dir, "del.pdf")
	if err := Delete(ctx, src, del, []int{2, 4}); err != nil {
		t.Fatal(err)
	}
	if got := ids(t, del, 0); !reflect.DeepEqual(got, []int{1, 3, 5}) {
		t.Fatalf("after delete = %v", got)
	}

	rot := filepath.Join(dir, "rot.pdf")
	if err := Rotate(ctx, src, rot, 180, []int{2}); err != nil {
		t.Fatal(err)
	}
	pages, _ = Pages(ctx, rot)
	if pages[1].Rotation != 180 || pages[0].Rotation != 0 {
		t.Fatalf("rotate = %+v", pages)
	}

	if err := Edit(ctx, src, out, []PageEdit{{Source: 9}}); !errors.Is(err, ErrInvalidPages) {
		t.Fatalf("out of range err = %v", err)
	}
	if err := Edit(ctx, src, out, nil); !errors.Is(err, ErrInvalidPages) {
		t.Fatalf("empty err = %v", err)
	}
	// The source is never modified.
	if got := ids(t, src, 0); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5}) {
		t.Fatalf("source changed: %v", got)
	}
}

func TestSplitMergeCollate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := makePDF(t, dir, "src", 6, 0)

	parts, err := Split(ctx, src, dir, []int{5, 3})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]int{{1, 2}, {3, 4}, {5, 6}}
	if len(parts) != 3 {
		t.Fatalf("parts = %v", parts)
	}
	for i, p := range parts {
		if got := ids(t, p, 0); !reflect.DeepEqual(got, want[i]) {
			t.Fatalf("part %d = %v, want %v", i, got, want[i])
		}
	}
	if _, err := Split(ctx, src, dir, []int{1}); !errors.Is(err, ErrInvalidPages) {
		t.Fatalf("split at 1 err = %v", err)
	}

	merged := filepath.Join(dir, "merged.pdf")
	if err := Merge(ctx, merged, parts[2], parts[0]); err != nil {
		t.Fatal(err)
	}
	if got := ids(t, merged, 0); !reflect.DeepEqual(got, []int{5, 6, 1, 2}) {
		t.Fatalf("merged = %v", got)
	}

	// Fronts 1,3,5 (offset 0 -> pages 1..3), backs scanned reversed: 6,4,2.
	front := makePDF(t, dir, "front", 3, 0)
	back := makePDF(t, dir, "back", 3, 10)
	out := filepath.Join(dir, "duplex.pdf")
	if err := Collate(ctx, front, back, out); err != nil {
		t.Fatal(err)
	}
	pages, _ := Pages(ctx, out)
	var got []string
	for _, p := range pages {
		n := int(p.Width+0.5-100) / 10
		if n > 10 {
			got = append(got, fmt.Sprintf("b%d", n-10))
		} else {
			got = append(got, fmt.Sprintf("f%d", n))
		}
	}
	if strings.Join(got, ",") != "f1,b3,f2,b2,f3,b1" {
		t.Fatalf("collated = %v", got)
	}
}

func TestCollateOrderUneven(t *testing.T) {
	if got := CollateOrder(3, 2); !reflect.DeepEqual(got, []int{1, 5, 2, 4, 3}) {
		t.Fatalf("CollateOrder(3,2) = %v", got)
	}
	if got := CollateOrder(1, 3); !reflect.DeepEqual(got, []int{1, 4, 3, 2}) {
		t.Fatalf("CollateOrder(1,3) = %v", got)
	}
}

func TestSplitRanges(t *testing.T) {
	r, err := SplitRanges(10, []int{4, 8, 4})
	if err != nil || !reflect.DeepEqual(r, [][2]int{{1, 3}, {4, 7}, {8, 10}}) {
		t.Fatalf("ranges = %v, %v", r, err)
	}
	if r, _ := SplitRanges(3, nil); !reflect.DeepEqual(r, [][2]int{{1, 3}}) {
		t.Fatalf("no split = %v", r)
	}
}

func TestDecrypt(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := makePDF(t, dir, "plain", 2, 0)
	enc := filepath.Join(dir, "enc.pdf")
	c := model.NewAESConfiguration("hunter2", "owner-secret", 256)
	if err := api.EncryptFile(ctx, src, enc, c); err != nil {
		t.Fatal(err)
	}
	if !IsEncrypted(ctx, enc) {
		t.Fatal("expected encrypted")
	}
	if IsEncrypted(ctx, src) {
		t.Fatal("plain file reported encrypted")
	}
	out := filepath.Join(dir, "dec.pdf")
	if _, err := Decrypt(ctx, enc, out, []string{"wrong"}); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("wrong password err = %v", err)
	}
	idx, err := Decrypt(ctx, enc, out, []string{"nope", "hunter2"})
	if err != nil || idx != 1 {
		t.Fatalf("Decrypt = %d, %v", idx, err)
	}
	if n, err := PageCount(ctx, out); err != nil || n != 2 {
		t.Fatalf("decrypted pages = %d, %v", n, err)
	}
	// Unencrypted input is copied through.
	if idx, err := Decrypt(ctx, src, filepath.Join(dir, "copy.pdf"), nil); err != nil || idx != -1 {
		t.Fatalf("plain Decrypt = %d, %v", idx, err)
	}
}

func TestTextToPDF(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	out := filepath.Join(dir, "text.pdf")
	var b strings.Builder
	b.WriteString("# Heading (with parens) and \\ backslash, café\n\n")
	for i := range 150 {
		fmt.Fprintf(&b, "Line %d: %s\n", i, strings.Repeat("lorem ipsum ", 12))
	}
	if err := TextToPDF(out, b.String()); err != nil {
		t.Fatal(err)
	}
	n, err := PageCount(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	if n < 3 {
		t.Fatalf("pages = %d, want several", n)
	}
	if err := TextToPDF(out, ""); err != nil {
		t.Fatal(err)
	}
	if n, err := PageCount(ctx, out); err != nil || n != 1 {
		t.Fatalf("empty text pages = %d, %v", n, err)
	}
}
