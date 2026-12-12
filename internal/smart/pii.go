package smart

import (
	"html"
	"io"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// PII kinds the detector reports.
const (
	PIISSN      = "ssn"
	PIIIBAN     = "iban"
	PIICard     = "card"
	PIIPhone    = "phone"
	PIIEmail    = "email"
	PIIPassport = "passport"
)

// PIIMatch is one piece of personal data found in text. Start and End are
// byte offsets into the scanned text.
type PIIMatch struct {
	Kind  string `json:"kind"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"-"`
}

type piiRule struct {
	kind string
	re   *regexp.Regexp
	// group is the capture group that holds the data (0 = whole match).
	group int
	valid func(string) bool
}

// Rules are listed by priority: when two matches overlap the earlier rule wins.
var piiRules = []piiRule{
	{kind: PIIIBAN, re: regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{2,4}){3,8}\b`), valid: validIBAN},
	{kind: PIICard, re: regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`), valid: validCard},
	{kind: PIISSN, re: regexp.MustCompile(`\b\d{3}[- ]\d{2}[- ]\d{4}\b`), valid: validSSN},
	{kind: PIIEmail, re: regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}`), valid: func(string) bool { return true }},
	{kind: PIIPassport, re: regexp.MustCompile(`(?i)\b(?:passport|reisepass|pass[\s-]?(?:no|nr|nummer))\b\.?(?:\s*(?:no\.?|number|nr\.?|nummer|#))?\s*[:#]?\s*([A-Z0-9]{6,9})\b`), group: 1, valid: validPassport},
	{kind: PIIPhone, re: regexp.MustCompile(`(?:(?:\+|\b00)[1-9]\d{0,2}[\s.\-]?(?:\(?\d{1,4}\)?[\s.\-]?){1,5}\d\b|\(?\b\d{3}\)?[\s.\-]\d{3}[\s.\-]\d{4}\b)`), valid: validPhone},
}

// DetectPII finds SSNs, IBANs, credit card numbers (Luhn-checked), phone
// numbers, email addresses and passport numbers next to a "passport" label.
// Matches never overlap and come back in text order.
func DetectPII(text string) []PIIMatch {
	var all []PIIMatch
	for _, rule := range piiRules {
		for _, loc := range rule.re.FindAllStringSubmatchIndex(text, -1) {
			s, e := loc[0], loc[1]
			if rule.group > 0 {
				s, e = loc[2*rule.group], loc[2*rule.group+1]
			}
			if s < 0 || !rule.valid(text[s:e]) {
				continue
			}
			all = append(all, PIIMatch{Kind: rule.kind, Start: s, End: e, Text: text[s:e]})
		}
	}
	// Keep earlier rules on overlap: all is ordered by rule priority.
	var out []PIIMatch
	for _, m := range all {
		clash := false
		for _, k := range out {
			if m.Start < k.End && k.Start < m.End {
				clash = true
				break
			}
		}
		if !clash {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

func digitsOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Luhn reports whether a digit string passes the Luhn checksum.
func Luhn(digits string) bool {
	if len(digits) < 2 {
		return false
	}
	sum, double := 0, false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if d < 0 || d > 9 {
			return false
		}
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

func validCard(s string) bool {
	d := digitsOf(s)
	if len(d) < 13 || len(d) > 19 || !Luhn(d) {
		return false
	}
	// Major networks start with 3 (Amex, Diners, JCB), 4, 5, 6 or 2 (Mastercard 2-series).
	if !strings.ContainsRune("23456", rune(d[0])) {
		return false
	}
	// All one digit repeated is a placeholder, not a card.
	return strings.Count(d, string(d[0])) != len(d)
}

var ibanLengths = map[string]int{
	"AT": 20, "BE": 16, "BG": 22, "CH": 21, "CY": 28, "CZ": 24, "DE": 22, "DK": 18, "EE": 20, "ES": 24,
	"FI": 18, "FR": 27, "GB": 22, "GR": 27, "HR": 21, "HU": 28, "IE": 22, "IS": 26, "IT": 27, "LI": 21,
	"LT": 20, "LU": 20, "LV": 21, "MT": 31, "NL": 18, "NO": 15, "PL": 28, "PT": 25, "RO": 24, "SE": 24,
	"SI": 19, "SK": 24,
}

// ValidIBAN checks the country length and the ISO 7064 mod-97 checksum.
func validIBAN(s string) bool {
	iban := strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	if len(iban) < 15 || len(iban) > 34 {
		return false
	}
	if n, ok := ibanLengths[iban[:2]]; ok && n != len(iban) {
		return false
	}
	rearranged := iban[4:] + iban[:4]
	var b strings.Builder
	for _, r := range rearranged {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteString(strconv.Itoa(int(r-'A') + 10))
		default:
			return false
		}
	}
	n, ok := new(big.Int).SetString(b.String(), 10)
	return ok && new(big.Int).Mod(n, big.NewInt(97)).Int64() == 1
}

func validSSN(s string) bool {
	d := digitsOf(s)
	if len(d) != 9 {
		return false
	}
	area, group, serial := d[:3], d[3:5], d[5:]
	return area != "000" && area != "666" && area[0] != '9' && group != "00" && serial != "0000"
}

func validPassport(s string) bool {
	hasDigit := false
	for _, r := range s {
		if unicode.IsDigit(r) {
			hasDigit = true
		}
	}
	return hasDigit
}

func validPhone(s string) bool {
	d := digitsOf(s)
	if len(d) < 8 || len(d) > 15 {
		return false
	}
	// Dates and decimal-looking runs are not phone numbers.
	return strings.Count(d, string(d[0])) != len(d)
}

// PIIPreview shows enough of a value to recognise it without repeating it.
func PIIPreview(kind, text string) string {
	switch kind {
	case PIIEmail:
		at := strings.LastIndex(text, "@")
		if at <= 0 {
			return "•••"
		}
		return text[:1] + "•••" + text[at:]
	case PIISSN:
		d := digitsOf(text)
		return "•••-••-" + d[len(d)-4:]
	}
	d := text
	if kind != PIIIBAN && kind != PIIPassport {
		d = digitsOf(text)
	} else {
		d = strings.ReplaceAll(text, " ", "")
	}
	if len(d) <= 4 {
		return "••••"
	}
	return "•••• " + d[len(d)-4:]
}

// ---- word boxes

// Word is one word of a page's text layer with its box in points
// (origin top left, as pdftotext -bbox reports it).
type Word struct {
	Text           string
	X0, Y0, X1, Y1 float64
}

// WordPage is one page's words in reading order.
type WordPage struct {
	Number        int
	Width, Height float64
	Words         []Word
}

var (
	bboxPageRe = regexp.MustCompile(`<page width="([\d.]+)" height="([\d.]+)"`)
	bboxWordRe = regexp.MustCompile(`<word xMin="([\d.\-]+)" yMin="([\d.\-]+)" xMax="([\d.\-]+)" yMax="([\d.\-]+)">([^<]*)</word>`)
)

// ParseBBox reads the XHTML written by `pdftotext -bbox`.
func ParseBBox(r io.Reader) ([]WordPage, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	s := string(raw)
	var out []WordPage
	pages := bboxPageRe.FindAllStringSubmatchIndex(s, -1)
	for i, p := range pages {
		end := len(s)
		if i+1 < len(pages) {
			end = pages[i+1][0]
		}
		w, _ := strconv.ParseFloat(s[p[2]:p[3]], 64)
		h, _ := strconv.ParseFloat(s[p[4]:p[5]], 64)
		page := WordPage{Number: i + 1, Width: w, Height: h}
		for _, m := range bboxWordRe.FindAllStringSubmatch(s[p[1]:end], -1) {
			f := func(x string) float64 { v, _ := strconv.ParseFloat(x, 64); return v }
			page.Words = append(page.Words, Word{Text: html.UnescapeString(m[5]), X0: f(m[1]), Y0: f(m[2]), X1: f(m[3]), Y1: f(m[4])})
		}
		out = append(out, page)
	}
	return out, nil
}

// PIIBox is an area of a page as fractions of its width and height, measured
// from the top left.
type PIIBox struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// PIIFinding is one detected value with where it sits on its page.
type PIIFinding struct {
	Kind    string   `json:"kind"`
	Preview string   `json:"preview"`
	Page    int      `json:"page"`
	Boxes   []PIIBox `json:"boxes"`
}

// padding around a word box, in points.
const boxPad = 1.5

// FindPIIInWords scans each page's text layer and returns the findings with
// their boxes. Boxes of consecutive words on one line are merged.
func FindPIIInWords(pages []WordPage) []PIIFinding {
	var out []PIIFinding
	for _, p := range pages {
		if p.Width <= 0 || p.Height <= 0 || len(p.Words) == 0 {
			continue
		}
		var b strings.Builder
		type span struct{ start, end int }
		spans := make([]span, len(p.Words))
		for i, w := range p.Words {
			if i > 0 {
				b.WriteByte(' ')
			}
			spans[i].start = b.Len()
			b.WriteString(w.Text)
			spans[i].end = b.Len()
		}
		for _, m := range DetectPII(b.String()) {
			var words []Word
			for i, sp := range spans {
				if sp.start < m.End && m.Start < sp.end {
					words = append(words, p.Words[i])
				}
			}
			if len(words) == 0 {
				continue
			}
			out = append(out, PIIFinding{Kind: m.Kind, Preview: PIIPreview(m.Kind, m.Text), Page: p.Number, Boxes: lineBoxes(words, p.Width, p.Height)})
		}
	}
	return out
}

// lineBoxes unions consecutive words that sit on the same line.
func lineBoxes(words []Word, pageW, pageH float64) []PIIBox {
	var lines [][]Word
	for _, w := range words {
		if n := len(lines); n > 0 {
			last := lines[n-1][len(lines[n-1])-1]
			mid := (w.Y0 + w.Y1) / 2
			if mid > last.Y0 && mid < last.Y1 {
				lines[n-1] = append(lines[n-1], w)
				continue
			}
		}
		lines = append(lines, []Word{w})
	}
	clamp := func(v float64) float64 { return max(0, min(1, v)) }
	var boxes []PIIBox
	for _, l := range lines {
		x0, y0, x1, y1 := l[0].X0, l[0].Y0, l[0].X1, l[0].Y1
		for _, w := range l[1:] {
			x0, y0, x1, y1 = min(x0, w.X0), min(y0, w.Y0), max(x1, w.X1), max(y1, w.Y1)
		}
		fx0, fy0 := clamp((x0-boxPad)/pageW), clamp((y0-boxPad)/pageH)
		fx1, fy1 := clamp((x1+boxPad)/pageW), clamp((y1+boxPad)/pageH)
		boxes = append(boxes, PIIBox{X: fx0, Y: fy0, W: fx1 - fx0, H: fy1 - fy0})
	}
	return boxes
}

// FindPIIInText scans plain text, for documents without word positions. The
// findings have no page or boxes.
func FindPIIInText(text string) []PIIFinding {
	var out []PIIFinding
	for _, m := range DetectPII(text) {
		out = append(out, PIIFinding{Kind: m.Kind, Preview: PIIPreview(m.Kind, m.Text), Boxes: []PIIBox{}})
	}
	return out
}
