package barcode

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/ingesttest"
	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/store"
)

func TestPlanSeparatorsASNAndPayments(t *testing.T) {
	epc := "BCD\n002\n1\nSCT\nBFSWDE33XXX\nFranz Mustermann\nDE12500105170648489890\nEUR12.34\n\nRF18539007547034\nInvoice 2026\n"
	swiss := swissSample()
	pages := []Page{
		{Codes: []string{"not a code"}},
		{Codes: []string{"PATCHT", "ASN0007"}},
		{Codes: nil},
		{Codes: []string{"CRATE-SPLIT"}},
		{Codes: []string{"ASN0042", epc}},
		{Codes: []string{swiss}},
	}
	pieces, rewrite := Plan(pages)
	if !rewrite || len(pieces) != 3 {
		t.Fatalf("pieces=%d rewrite=%v", len(pieces), rewrite)
	}
	if len(pieces[0].Pages) != 1 || pieces[0].Pages[0] != 1 || pieces[0].ASN != nil {
		t.Fatalf("first piece: %+v", pieces[0])
	}
	if pieces[1].ASN == nil || *pieces[1].ASN != 7 || pieces[1].Pages[0] != 3 {
		t.Fatalf("separator ASN should apply to the following page: %+v", pieces[1])
	}
	if pieces[2].ASN == nil || *pieces[2].ASN != 42 || pieces[2].Pages[0] != 5 || pieces[2].Pages[1] != 6 {
		t.Fatalf("third piece: %+v", pieces[2])
	}
	var pay Payment
	if err := json.Unmarshal(pieces[2].Payment, &pay); err != nil {
		t.Fatal(err)
	}
	if pay.Kind != "epc" || pay.IBAN != "DE12500105170648489890" || pay.Amount != "12.34" || pay.Currency != "EUR" || pay.Name != "Franz Mustermann" {
		t.Fatalf("epc: %+v", pay)
	}
	// The EPC on page 5 wins; page 6's Swiss code is kept only if the piece has none.
	// A following piece would take the Swiss code. Check the parser directly.
	raw, ok := parsePayment(swiss)
	if !ok {
		t.Fatal("swiss payload did not parse")
	}
	pay = Payment{}
	if err := json.Unmarshal(raw, &pay); err != nil {
		t.Fatal(err)
	}
	if pay.Kind != "swiss-qr" || pay.IBAN != "CH4431999123000889012" || pay.Amount != "1949.75" || pay.Currency != "CHF" || pay.Reference != "210000000003139471430009017" {
		t.Fatalf("swiss: %+v", pay)
	}
}

func TestPlanNoSeparatorKeepsOnePiece(t *testing.T) {
	pieces, rewrite := Plan([]Page{{Codes: []string{"ASN12"}}, {Codes: nil}})
	if rewrite || len(pieces) != 1 || pieces[0].ASN == nil || *pieces[0].ASN != 12 || len(pieces[0].Pages) != 2 {
		t.Fatalf("pieces=%+v rewrite=%v", pieces, rewrite)
	}
}

func swissSample() string {
	lines := []string{
		"SPC", "0200", "1", "CH44 3199 9123 0008 8901 2",
		"S", "Robert Schneider AG", "Rue du Lac", "1268", "2501", "Biel", "CH",
		"", "", "", "", "", "", "",
		"1949.75", "CHF",
		"S", "Pia Rutschmann", "Grosse Marktgasse", "28", "9400", "Rorschach", "CH",
		"QRR", "210000000003139471430009017", "Order of 15 June 2020", "EPD",
	}
	out := lines[0]
	for _, l := range lines[1:] {
		out += "\n" + l
	}
	return out + "\n"
}

func TestDecodeQRRoundTrip(t *testing.T) {
	payload := "BCD\n002\n1\nSCT\nBFSWDE33XXX\nFranz Mustermann\nDE12500105170648489890\nEUR12.34\n\n\nInvoice\n"
	path := qrPNG(t, payload)
	got, err := decodeFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != payload {
		t.Fatalf("decoded %#v", got)
	}
	raw, ok := parsePayment(got[0])
	if !ok {
		t.Fatal("decoded EPC did not parse")
	}
	var pay Payment
	if err := json.Unmarshal(raw, &pay); err != nil || pay.Amount != "12.34" {
		t.Fatalf("pay=%+v err=%v", pay, err)
	}
	asnPath := qrPNG(t, "ASN00042")
	codes, err := decodeFile(asnPath)
	if err != nil || len(codes) != 1 {
		t.Fatalf("asn codes=%v err=%v", codes, err)
	}
	n, ok := parseASN(codes[0])
	if !ok || n != 42 {
		t.Fatalf("asn %d ok=%v from %q", n, ok, codes[0])
	}
}

func TestHandleSetsASNWithoutSplitting(t *testing.T) {
	env := ingesttest.New(t)
	ctx := context.Background()
	png := qrPNG(t, "CRATE-ASN:15")
	f, err := os.Open(png)
	if err != nil {
		t.Fatal(err)
	}
	p := New(env.Ingest, env.Storage, "", env.Log)
	env.Ingest.SetPreStage(p.PreStage)
	doc, err := env.Ingest.IngestReader(ctx, f, "label.png", ingest.Options{Source: "consume", Title: "Label"})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(Payload{DocumentID: doc.ID})
	if err := p.Handle(ctx, &store.Job{Payload: raw}); err != nil {
		t.Fatal(err)
	}
	got, err := env.Store.GetDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ASN == nil || *got.ASN != 15 {
		t.Fatalf("asn = %v", got.ASN)
	}
	var jobs int
	if err := env.Store.QueryRow(ctx, `SELECT COUNT(*) FROM jobs WHERE type = ? AND document_id = ?`, pipeline.JobType, doc.ID).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("pipeline jobs = %d", jobs)
	}
}

func TestHandleSplitsOnSeparator(t *testing.T) {
	env := ingesttest.New(t)
	ctx := context.Background()
	dir := t.TempDir()
	var parts []string
	for i := 1; i <= 4; i++ {
		p := filepath.Join(dir, "p"+string(rune('0'+i))+".pdf")
		if err := pdfops.TextToPDF(p, "page body"); err != nil {
			t.Fatal(err)
		}
		parts = append(parts, p)
	}
	scan := filepath.Join(dir, "scan.pdf")
	if err := pdfops.Merge(ctx, scan, parts...); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(scan)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := env.Ingest.IngestReader(ctx, f, "scan.pdf", ingest.Options{Source: "consume", Title: "Scanner"})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	images := []string{
		blankPNG(t),
		qrPNG(t, "CRATE-SPLIT"),
		qrPNG(t, "BCD\n002\n1\nSCT\n\nAda Lovelace\nGB33BUKB20201555555555\nGBP10.00\n\n\nRent\n"),
		qrPNG(t, "ASN0008"),
	}
	p := New(env.Ingest, env.Storage, "", env.Log)
	p.raster = func(context.Context, string, string) ([]string, error) { return images, nil }
	raw, _ := json.Marshal(Payload{DocumentID: doc.ID})
	if err := p.Handle(ctx, &store.Job{Payload: raw}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Store.GetDocument(ctx, doc.ID); err == nil {
		t.Fatal("original scan should have been removed after the split")
	}
	docs := env.Docs(t)
	if len(docs) != 2 {
		t.Fatalf("live docs = %d", len(docs))
	}
	if docs[0].Title != "Scanner (part 1)" || docs[0].Source != "consume" || len(docs[0].PaymentInfo) != 0 {
		t.Fatalf("part 1: %+v", docs[0])
	}
	if docs[1].Title != "Scanner (part 2)" || docs[1].ASN == nil || *docs[1].ASN != 8 {
		t.Fatalf("part 2 asn: title=%s asn=%v", docs[1].Title, docs[1].ASN)
	}
	var pay Payment
	if err := json.Unmarshal(docs[1].PaymentInfo, &pay); err != nil {
		t.Fatal(err)
	}
	if pay.Kind != "epc" || pay.Currency != "GBP" || pay.Amount != "10.00" || pay.IBAN != "GB33BUKB20201555555555" {
		t.Fatalf("payment %+v", pay)
	}
}

func TestHandleDegradesWithoutPdftoppm(t *testing.T) {
	env := ingesttest.New(t)
	ctx := context.Background()
	dir := t.TempDir()
	pdf := filepath.Join(dir, "one.pdf")
	if err := pdfops.TextToPDF(pdf, "hello"); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(pdf)
	if err != nil {
		t.Fatal(err)
	}
	p := New(env.Ingest, env.Storage, "", env.Log)
	env.Ingest.SetPreStage(p.PreStage)
	doc, err := env.Ingest.IngestReader(ctx, f, "one.pdf", ingest.Options{Source: "upload"})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if p.Available() {
		t.Fatal("expected rasterizer to be unavailable")
	}
	raw, _ := json.Marshal(Payload{DocumentID: doc.ID})
	if err := p.Handle(ctx, &store.Job{Payload: raw}); err != nil {
		t.Fatal(err)
	}
	got, err := env.Store.GetDocument(ctx, doc.ID)
	if err != nil || got.ASN != nil {
		t.Fatalf("doc=%v err=%v", got, err)
	}
	var jobs int
	if err := env.Store.QueryRow(ctx, `SELECT COUNT(*) FROM jobs WHERE type = ?`, pipeline.JobType).Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("jobs=%d err=%v", jobs, err)
	}
}

func qrPNG(t *testing.T, text string) string {
	t.Helper()
	w := qrcode.NewQRCodeWriter()
	matrix, err := w.Encode(text, gozxing.BarcodeFormat_QR_CODE, 360, 360, map[gozxing.EncodeHintType]any{
		gozxing.EncodeHintType_MARGIN: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "qr.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, matrix); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func blankPNG(t *testing.T) string {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 80, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 80; x++ {
			img.SetGray(x, y, color.Gray{Y: 240})
		}
	}
	path := filepath.Join(t.TempDir(), "blank.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	return path
}
