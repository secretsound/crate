package ai

import "strings"

const (
	chunkSize    = 1200
	chunkOverlap = 200
	maxChunks    = 64
)

// Piece is one embeddable slice of a document.
type Piece struct {
	Page *int
	Text string
}

// ChunkDocument splits a document by page when any page has text, and
// otherwise splits the whole extracted text. Long pages are split further.
func ChunkDocument(pages []PageText, content string) []Piece {
	var pieces []Piece
	any := false
	for _, p := range pages {
		text := strings.TrimSpace(p.Content)
		if text == "" {
			continue
		}
		any = true
		n := p.Number
		for _, part := range splitText(text, chunkSize, chunkOverlap) {
			pieces = append(pieces, Piece{Page: &n, Text: part})
			if len(pieces) >= maxChunks {
				return pieces
			}
		}
	}
	if any {
		return pieces
	}
	for _, part := range splitText(content, chunkSize, chunkOverlap) {
		pieces = append(pieces, Piece{Text: part})
		if len(pieces) >= maxChunks {
			return pieces
		}
	}
	return pieces
}

// PageText is the text of one page.
type PageText struct {
	Number  int
	Content string
}

func splitText(s string, size, overlap int) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	r := []rune(s)
	if len(r) <= size {
		return []string{string(r)}
	}
	if overlap < 0 || overlap >= size {
		overlap = 0
	}
	var out []string
	for start := 0; start < len(r); {
		end := start + size
		if end > len(r) {
			end = len(r)
		}
		part := strings.TrimSpace(string(r[start:end]))
		if part != "" {
			out = append(out, part)
		}
		if end == len(r) {
			break
		}
		next := end - overlap
		if next <= start {
			next = end
		}
		start = next
	}
	return out
}
