package smart

import (
	"strings"
	"testing"
)

func kinds(ms []PIIMatch) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Kind+":"+m.Text)
	}
	return out
}

func TestLuhn(t *testing.T) {
	for _, ok := range []string{"4111111111111111", "5555555555554444", "378282246310005", "6011111111111117", "79927398713"} {
		if !Luhn(ok) {
			t.Errorf("%s should pass Luhn", ok)
		}
	}
	for _, bad := range []string{"4111111111111112", "1234567890123456", "", "7", "4111a11111111111"} {
		if Luhn(bad) {
			t.Errorf("%q should fail Luhn", bad)
		}
	}
}

func TestDetectPII(t *testing.T) {
	text := "Contact: jane.doe+tax@example.co.uk or +1 (415) 555-2671.\n" +
		"SSN 123-45-6789, card 4111 1111 1111 1111, IBAN DE89 3704 0044 0532 0130 00.\n" +
		"Passport No: X1234567. Ref 2024-01-15 and order 1234567890123456."
	got := kinds(DetectPII(text))
	want := []string{
		"email:jane.doe+tax@example.co.uk",
		"phone:+1 (415) 555-2671",
		"ssn:123-45-6789",
		"card:4111 1111 1111 1111",
		"iban:DE89 3704 0044 0532 0130 00",
		"passport:X1234567",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestDetectPIIRejectsLookAlikes(t *testing.T) {
	for _, s := range []string{
		"000-12-3456",                      // SSN area 000
		"666-12-3456",                      // SSN area 666
		"912-34-5678",                      // SSN area 9xx
		"123-00-4567",                      // SSN group 00
		"4111 1111 1111 1112",              // fails Luhn
		"1111 1111 1111 1111",              // Luhn-valid placeholder
		"Passport number: ABCDEFGH",        // no digit
		"Call 12345",                       // too short
		"2024-01-15",                       // date
		"user@localhost",                   // no TLD
		"Invoice 20240115 total 123456789", // plain numbers
	} {
		if got := DetectPII(s); len(got) != 0 {
			t.Errorf("%q should have no matches, got %v", s, kinds(got))
		}
	}
}

func TestDetectPIIRejectsBadIBAN(t *testing.T) {
	for _, s := range []string{"DE89 3704 0044 0532 0130 01", "DE89 3704 0044 0532 0130", "XX00 1234 5678 9012 3456"} {
		for _, m := range DetectPII(s) {
			if m.Kind == PIIIBAN {
				t.Errorf("%q is not a valid IBAN", s)
			}
		}
	}
}

func TestDetectPIIInternational(t *testing.T) {
	cases := map[string]string{
		"GB82 WEST 1234 5698 7654 32":       "iban",
		"FR76 3000 6000 0112 3456 7890 189": "iban",
		"NL91ABNA0417164300":                "iban",
		"+49 30 12345678":                   "phone",
		"0049 30 12345678":                  "phone",
		"415-555-2671":                      "phone",
		"378282246310005":                   "card",
		"3782 822463 10005":                 "card",
		"Reisepass: C01X00T47":              "passport",
		"123 45 6789":                       "ssn",
	}
	for text, kind := range cases {
		got := DetectPII(text)
		if len(got) != 1 || got[0].Kind != kind {
			t.Errorf("%q: got %v, want one %s", text, kinds(got), kind)
		}
	}
}

func TestDetectPIIOverlapPrefersStrongerRule(t *testing.T) {
	// The digits of a card also look like a phone number; the card wins.
	got := DetectPII("4111 1111 1111 1111")
	if len(got) != 1 || got[0].Kind != PIICard {
		t.Fatalf("got %v", kinds(got))
	}
	// Offsets index the scanned text.
	text := "x " + "4111111111111111" + " y"
	m := DetectPII(text)[0]
	if text[m.Start:m.End] != "4111111111111111" {
		t.Fatalf("offsets %d-%d", m.Start, m.End)
	}
}

func TestPIIPreview(t *testing.T) {
	for _, c := range []struct{ kind, in, want string }{
		{PIICard, "4111 1111 1111 1111", "•••• 1111"},
		{PIISSN, "123-45-6789", "•••-••-6789"},
		{PIIEmail, "jane@example.com", "j•••@example.com"},
		{PIIIBAN, "DE89 3704 0044 0532 0130 00", "•••• 3000"},
		{PIIPassport, "X1234567", "•••• 4567"},
	} {
		got := PIIPreview(c.kind, c.in)
		if c.kind == PIIIBAN {
			c.want = "•••• 3000"
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.kind, got, c.want)
		}
		if strings.Contains(got, strings.ReplaceAll(c.in, " ", "")) {
			t.Errorf("preview leaks the value: %q", got)
		}
	}
}

const bboxSample = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd">
<html xmlns="http://www.w3.org/1999/xhtml">
<head><title></title></head>
<body>
  <doc>
    <page width="600.000000" height="800.000000">
      <word xMin="50.000000" yMin="100.000000" xMax="90.000000" yMax="112.000000">Card</word>
      <word xMin="100.000000" yMin="100.000000" xMax="130.000000" yMax="112.000000">4111</word>
      <word xMin="135.000000" yMin="100.000000" xMax="165.000000" yMax="112.000000">1111</word>
      <word xMin="170.000000" yMin="100.000000" xMax="200.000000" yMax="112.000000">1111</word>
      <word xMin="205.000000" yMin="100.000000" xMax="235.000000" yMax="112.000000">1111</word>
    </page>
    <page width="600.000000" height="800.000000">
      <word xMin="50.000000" yMin="50.000000" xMax="150.000000" yMax="62.000000">a&amp;b@example.com</word>
      <word xMin="50.000000" yMin="70.000000" xMax="150.000000" yMax="82.000000">nothing</word>
    </page>
  </doc>
</body>
</html>`

func TestParseBBoxAndFindPII(t *testing.T) {
	pages, err := ParseBBox(strings.NewReader(bboxSample))
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || pages[0].Width != 600 || len(pages[0].Words) != 5 || pages[1].Words[0].Text != "a&b@example.com" {
		t.Fatalf("pages = %+v", pages)
	}
	found := FindPIIInWords(pages)
	if len(found) != 2 {
		t.Fatalf("findings = %+v", found)
	}
	card := found[0]
	if card.Kind != PIICard || card.Page != 1 || len(card.Boxes) != 1 || card.Preview != "•••• 1111" {
		t.Fatalf("card = %+v", card)
	}
	// One merged box over the four number words, with a little padding; "Card" is excluded.
	b := card.Boxes[0]
	near := func(a, b float64) bool { return a-b < 1e-6 && b-a < 1e-6 }
	if !near(b.X, (100-boxPad)/600) || !near(b.X+b.W, (235+boxPad)/600) || !near(b.Y, (100-boxPad)/800) || !near(b.Y+b.H, (112+boxPad)/800) {
		t.Fatalf("box = %+v", b)
	}
	if found[1].Kind != PIIEmail || found[1].Page != 2 {
		t.Fatalf("email = %+v", found[1])
	}
}

func TestFindPIIBoxesSplitByLine(t *testing.T) {
	pages := []WordPage{{Number: 1, Width: 100, Height: 100, Words: []Word{
		{Text: "4111 1111", X0: 10, Y0: 10, X1: 50, Y1: 20},
		{Text: "1111 1111", X0: 10, Y0: 30, X1: 50, Y1: 40}, // next line
	}}}
	f := FindPIIInWords(pages)
	if len(f) != 1 || len(f[0].Boxes) != 2 {
		t.Fatalf("a number wrapped over two lines needs two boxes: %+v", f)
	}
}

func TestFindPIIInText(t *testing.T) {
	f := FindPIIInText("mail me at a@b.com")
	if len(f) != 1 || f[0].Page != 0 || len(f[0].Boxes) != 0 || f[0].Kind != PIIEmail {
		t.Fatalf("findings = %+v", f)
	}
}
