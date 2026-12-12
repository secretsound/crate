package barcode

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Separator payloads. PATCHT is the paperless-ngx separator sheet; CRATE-SPLIT
// is Crate's own. A separator page is removed and the scan is cut there.
func isSeparator(raw string) bool {
	s := strings.ToUpper(strings.TrimSpace(strings.Trim(raw, "\x00")))
	switch s {
	case "PATCHT", "CRATE-SPLIT", "CRATE:SPLIT", "CRATE SPLIT":
		return true
	default:
		return false
	}
}

var asnPattern = regexp.MustCompile(`(?i)^(?:CRATE[-: ]?)?ASN[-: ]*(\d{1,12})$`)

// asnURLPattern matches the QR payload printed on Crate's labels: a URL or
// path ending in /asn/<number>.
var asnURLPattern = regexp.MustCompile(`(?i)^(?:https?://[^/\s]+)?(?:/[^\s?#]*)?/asn/(\d{1,12})/?(?:[?#]\S*)?$`)

func parseASN(raw string) (int64, bool) {
	text := strings.TrimSpace(strings.Trim(raw, "\x00"))
	m := asnPattern.FindStringSubmatch(text)
	if m == nil {
		m = asnURLPattern.FindStringSubmatch(text)
	}
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || n < 1 {
		return 0, false
	}
	return n, true
}

// CoverPrefix starts the payload of a printable cover sheet.
const CoverPrefix = "CRATE-COVER:"

// ParseCover returns the token of a cover sheet payload (CRATE-COVER:<token>).
func ParseCover(raw string) (string, bool) {
	s := strings.TrimSpace(strings.Trim(raw, "\x00"))
	if len(s) <= len(CoverPrefix) || !strings.EqualFold(s[:len(CoverPrefix)], CoverPrefix) {
		return "", false
	}
	token := strings.ToUpper(strings.TrimSpace(s[len(CoverPrefix):]))
	for _, r := range token {
		if !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') {
			return "", false
		}
	}
	return token, token != ""
}

// Payment is the structured form of an EPC / GiroCode or a Swiss QR-bill.
type Payment struct {
	Kind      string `json:"kind"` // epc or swiss-qr
	Name      string `json:"name,omitempty"`
	IBAN      string `json:"iban,omitempty"`
	BIC       string `json:"bic,omitempty"`
	Amount    string `json:"amount,omitempty"`
	Currency  string `json:"currency,omitempty"`
	Reference string `json:"reference,omitempty"`
	Message   string `json:"message,omitempty"`
}

func parsePayment(raw string) (json.RawMessage, bool) {
	text := strings.ReplaceAll(strings.TrimSpace(strings.Trim(raw, "\x00")), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	var p *Payment
	switch {
	case strings.HasPrefix(text, "BCD\n"):
		p = parseEPC(text)
	case strings.HasPrefix(text, "SPC\n"):
		p = parseSwiss(text)
	default:
		return nil, false
	}
	if p == nil {
		return nil, false
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, false
	}
	return b, true
}

func parseEPC(text string) *Payment {
	lines := strings.Split(text, "\n")
	if len(lines) < 8 || strings.TrimSpace(lines[0]) != "BCD" {
		return nil
	}
	iban := compactIBAN(field(lines, 6))
	if !looksLikeIBAN(iban) {
		return nil
	}
	p := &Payment{
		Kind:      "epc",
		BIC:       strings.TrimSpace(field(lines, 4)),
		Name:      strings.TrimSpace(field(lines, 5)),
		IBAN:      iban,
		Reference: strings.TrimSpace(field(lines, 9)),
		Message:   strings.TrimSpace(field(lines, 10)),
	}
	if cur, amt, ok := parseEPCAmount(field(lines, 7)); ok {
		p.Currency, p.Amount = cur, amt
	}
	return p
}

func parseEPCAmount(s string) (currency, amount string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", false
	}
	if len(s) < 4 {
		return "", "", false
	}
	cur := strings.ToUpper(s[:3])
	for _, r := range cur {
		if r < 'A' || r > 'Z' {
			return "", "", false
		}
	}
	amt := strings.TrimSpace(strings.ReplaceAll(s[3:], ",", "."))
	if amt == "" {
		return cur, "", true
	}
	if _, err := strconv.ParseFloat(amt, 64); err != nil {
		return "", "", false
	}
	return cur, amt, true
}

func parseSwiss(text string) *Payment {
	lines := strings.Split(text, "\n")
	if len(lines) < 31 || strings.TrimSpace(lines[0]) != "SPC" {
		return nil
	}
	iban := compactIBAN(field(lines, 3))
	if !looksLikeIBAN(iban) {
		return nil
	}
	p := &Payment{
		Kind:     "swiss-qr",
		IBAN:     iban,
		Name:     strings.TrimSpace(field(lines, 5)),
		Amount:   strings.TrimSpace(strings.ReplaceAll(field(lines, 18), ",", ".")),
		Currency: strings.ToUpper(strings.TrimSpace(field(lines, 19))),
		Message:  strings.TrimSpace(field(lines, 29)),
	}
	if refType := strings.ToUpper(strings.TrimSpace(field(lines, 27))); refType == "QRR" || refType == "SCOR" {
		p.Reference = strings.TrimSpace(field(lines, 28))
	}
	if p.Amount != "" {
		if _, err := strconv.ParseFloat(p.Amount, 64); err != nil {
			p.Amount = ""
		}
	}
	return p
}

func field(lines []string, i int) string {
	if i < 0 || i >= len(lines) {
		return ""
	}
	return lines[i]
}

func compactIBAN(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func looksLikeIBAN(s string) bool {
	if len(s) < 15 || len(s) > 34 {
		return false
	}
	for _, r := range s[:2] {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	for _, r := range s[2:4] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Page is the barcodes found on one page, in reading order.
type Page struct {
	Codes []string
}

// Piece is a document to keep after separator pages are removed.
type Piece struct {
	Pages   []int // 1-based, inclusive of only content pages
	ASN     *int64
	Payment json.RawMessage
	// Cover is the token of the cover sheet this piece follows ("" if none).
	Cover string
}

func classify(codes []string) (sep bool, asn *int64, pay json.RawMessage, cover string) {
	for _, c := range codes {
		if isSeparator(c) {
			sep = true
		}
		if tok, ok := ParseCover(c); ok && cover == "" {
			sep, cover = true, tok // a cover sheet also separates documents
		}
		if asn == nil {
			if n, ok := parseASN(c); ok {
				asn = &n
			}
		}
		if len(pay) == 0 {
			if p, ok := parsePayment(c); ok {
				pay = p
			}
		}
	}
	return sep, asn, pay, cover
}

// Plan decides how a scan splits. rewrite is true when at least one separator
// or cover page has to be dropped. An ASN or payment code printed on a
// separator page applies to the document that follows it. A cover sheet's
// metadata applies to the pages after it up to the next separator.
func Plan(pages []Page) (pieces []Piece, rewrite bool) {
	type acc struct {
		pages []int
		asn   *int64
		pay   json.RawMessage
		cover string
	}
	var cur *acc
	var heldASN *int64
	var heldPay json.RawMessage
	var heldCover string
	flush := func() {
		if cur == nil || len(cur.pages) == 0 {
			return
		}
		pieces = append(pieces, Piece{Pages: cur.pages, ASN: cur.asn, Payment: cur.pay, Cover: cur.cover})
		cur = nil
	}
	for i, page := range pages {
		sep, asn, pay, cover := classify(page.Codes)
		if sep {
			rewrite = true
			flush()
			heldCover = cover
			if asn != nil {
				heldASN = asn
			}
			if len(pay) > 0 {
				heldPay = pay
			}
			continue
		}
		if cur == nil {
			cur = &acc{}
		}
		if heldCover != "" && cur.cover == "" {
			cur.cover = heldCover
			heldCover = ""
		}
		if heldASN != nil && cur.asn == nil {
			cur.asn = heldASN
			heldASN = nil
		}
		if len(heldPay) > 0 && len(cur.pay) == 0 {
			cur.pay = heldPay
			heldPay = nil
		}
		cur.pages = append(cur.pages, i+1)
		if cur.asn == nil && asn != nil {
			cur.asn = asn
		}
		if len(cur.pay) == 0 && len(pay) > 0 {
			cur.pay = pay
		}
	}
	flush()
	return pieces, rewrite
}
