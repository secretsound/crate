package ingest

import "testing"

func TestDetectMime(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	tests := []struct {
		name     string
		head     []byte
		filename string
		want     string
	}{
		{"pdf", []byte("%PDF-1.7\n"), "x.bin", "application/pdf"},
		{"png wrong ext", png, "photo.jpg", "image/png"},
		{"markdown", []byte("# Title\nhello"), "notes.md", "text/markdown"},
		{"plain text", []byte("hello"), "notes", "text/plain"},
		{"csv", []byte("a,b\n1,2"), "data.csv", "text/csv"},
		{"docx is zip", []byte("PK\x03\x04"), "letter.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{"zip", []byte("PK\x03\x04"), "bundle.zip", "application/zip"},
		{"unknown binary", []byte{0, 1, 2, 3}, "blob", "application/octet-stream"},
		{"heic by ext", []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c'}, "IMG_1.HEIC", "image/heic"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectMime(tc.head, tc.filename); got != tc.want {
				t.Fatalf("DetectMime = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFilenames(t *testing.T) {
	tests := []struct{ in, clean, title string }{
		{"report.pdf", "report.pdf", "report"},
		{"../../etc/passwd", "passwd", "passwd"},
		{`C:\Users\me\scan_2025_01.pdf`, "scan_2025_01.pdf", "scan 2025 01"},
		{"", "upload", "upload"},
		{".pdf", ".pdf", "Untitled"},
		{"tab\there.txt", "tabhere.txt", "tabhere"},
	}
	for _, tc := range tests {
		c := cleanFilename(tc.in)
		if c != tc.clean {
			t.Errorf("cleanFilename(%q) = %q, want %q", tc.in, c, tc.clean)
		}
		if got := TitleFromFilename(c); got != tc.title {
			t.Errorf("TitleFromFilename(%q) = %q, want %q", c, got, tc.title)
		}
	}
}
