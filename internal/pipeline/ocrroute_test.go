package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

type fakeEngine struct {
	name     string
	checkErr error
	err      error
	out      OCROutput
	calls    int
	sawNeed  bool
}

func (f *fakeEngine) Name() string                          { return f.name }
func (f *fakeEngine) Check(context.Context, OCRInput) error { return f.checkErr }
func (f *fakeEngine) Recognize(_ context.Context, in OCRInput) (OCROutput, error) {
	f.calls++
	f.sawNeed = in.NeedConfidence
	return f.out, f.err
}

func engines(es ...*fakeEngine) []OCREngine {
	out := make([]OCREngine, len(es))
	for i, e := range es {
		out[i] = e
	}
	return out
}

func TestChainFirstGoodEngineWins(t *testing.T) {
	a := &fakeEngine{name: "a", out: OCROutput{Archive: "a.pdf", Confidence: 0.9}}
	b := &fakeEngine{name: "b", out: OCROutput{Text: "b text", Confidence: 0.9}}
	res := RunOCRChain(context.Background(), engines(a, b), OCRInput{}, 0.5)
	if res.Engine != "a" || res.Archive != "a.pdf" || b.calls != 0 {
		t.Fatalf("res = %+v, b called %d", res, b.calls)
	}
	if !a.sawNeed {
		t.Fatal("first engine should be asked to judge its confidence because another follows")
	}
}

func TestChainFallsBackOnErrorAndSkips(t *testing.T) {
	a := &fakeEngine{name: "a", err: errors.New("boom")}
	b := &fakeEngine{name: "b", checkErr: errors.New("not configured")}
	c := &fakeEngine{name: "c", out: OCROutput{Text: "from c", Confidence: -1}}
	res := RunOCRChain(context.Background(), engines(a, b, c), OCRInput{}, 0.5)
	if res.Engine != "c" || res.Text != "from c" {
		t.Fatalf("res = %+v", res)
	}
	if b.calls != 0 {
		t.Fatal("an engine that fails Check must not run")
	}
	var statuses []string
	for _, at := range res.Attempts {
		statuses = append(statuses, at.Engine+":"+at.Status)
	}
	if strings.Join(statuses, ",") != "a:failed,b:skipped,c:used" {
		t.Fatalf("attempts = %v", statuses)
	}
	if c.sawNeed {
		t.Fatal("the last engine need not judge its confidence")
	}
}

func TestChainFallsBackOnLowConfidenceAndKeepsArchive(t *testing.T) {
	a := &fakeEngine{name: "a", out: OCROutput{Archive: "a.pdf", Confidence: 0.2}}
	b := &fakeEngine{name: "b", out: OCROutput{Text: "clean", Confidence: 0.8}}
	res := RunOCRChain(context.Background(), engines(a, b), OCRInput{}, 0.5)
	if res.Engine != "b" || res.Text != "clean" {
		t.Fatalf("res = %+v", res)
	}
	if res.Archive != "a.pdf" {
		t.Fatalf("the archive PDF of the first engine should be kept, got %q", res.Archive)
	}
}

func TestChainUsesBestWhenAllAreLow(t *testing.T) {
	a := &fakeEngine{name: "a", out: OCROutput{Text: "meh", Confidence: 0.3}}
	b := &fakeEngine{name: "b", out: OCROutput{Text: "slightly better", Confidence: 0.4}}
	c := &fakeEngine{name: "c", out: OCROutput{Text: "worst", Confidence: 0.1}}
	res := RunOCRChain(context.Background(), engines(a, b, c), OCRInput{}, 0.5)
	if res.Engine != "b" || res.Text != "slightly better" {
		t.Fatalf("res = %+v", res)
	}
}

func TestChainAllFail(t *testing.T) {
	a := &fakeEngine{name: "a", err: errors.New("x")}
	b := &fakeEngine{name: "b", checkErr: errors.New("y")}
	res := RunOCRChain(context.Background(), engines(a, b), OCRInput{}, 0.5)
	if res.Engine != "" || res.Text != "" || res.Archive != "" || len(res.Attempts) != 2 {
		t.Fatalf("res = %+v", res)
	}
}

func TestChainStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a := &fakeEngine{name: "a", out: OCROutput{Confidence: 1}}
	res := RunOCRChain(ctx, engines(a), OCRInput{}, 0.5)
	if a.calls != 0 || res.Engine != "" {
		t.Fatalf("res = %+v", res)
	}
}

func TestTextQuality(t *testing.T) {
	good := strings.Repeat("Invoice number 12345 for the month of March, total due 99.00 EUR. Thank you for your business. ", 5)
	garbage := strings.Repeat("l;|~ ^^ #@! [] i1l| 0O0 -_- ,.' `` \\/ ", 12)
	cases := []struct {
		name     string
		text     string
		pages    int
		min, max float64
	}{
		{"clean prose", good, 1, 0.8, 1},
		{"garbage", garbage, 1, 0, 0.35},
		{"empty", "  \n ", 1, 0, 0},
		{"sparse page", "Hi", 1, 0, 0.05},
		{"same text over many pages is sparse", good, 20, 0, 0.5},
		{"german", strings.Repeat("Rechnung Nr. 4711 für Januar, Gesamtbetrag 120,50 Euro, zahlbar bis Ende des Monats. ", 5), 1, 0.8, 1},
	}
	for _, c := range cases {
		q := TextQuality(c.text, c.pages)
		if q < c.min || q > c.max {
			t.Errorf("%s: quality %.2f not in [%.2f, %.2f]", c.name, q, c.min, c.max)
		}
	}
}

func TestNormalizeAndValidateConfig(t *testing.T) {
	got, err := NormalizeEngines([]string{" Tesseract ", "vision", "VISION", "remote"})
	if err != nil || strings.Join(got, ",") != "ocrmypdf,vision,remote" {
		t.Fatalf("got %v err %v", got, err)
	}
	if _, err := NormalizeEngines([]string{"abbyy"}); err == nil {
		t.Fatal("unknown engine should be rejected")
	}
	if _, err := NormalizeEngines(nil); err == nil {
		t.Fatal("an empty chain should be rejected")
	}
	cfg := OCRConfig{Engines: []string{"ocrmypdf", "remote"}, MinConfidence: 0.5}
	if err := cfg.Validate(); err == nil {
		t.Fatal("remote without an address should be rejected")
	}
	cfg.RemoteURL = "ftp://x"
	if err := cfg.Validate(); err == nil {
		t.Fatal("non-http address should be rejected")
	}
	cfg.RemoteURL = "http://ocr.local:9000/ocr"
	if err := cfg.Validate(); err != nil || cfg.VisionMaxPages != defaultVisionMaxPages {
		t.Fatalf("valid config: %v %+v", err, cfg)
	}
	cfg.MinConfidence = 2
	if err := cfg.Validate(); err == nil {
		t.Fatal("minConfidence above 1 should be rejected")
	}
}

func testImage(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "scan.png")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return p
}

type fakeVision struct {
	ready error
	text  string
	err   error
	calls int
	mime  string
}

func (f *fakeVision) VisionReady(context.Context) error { return f.ready }
func (f *fakeVision) VisionOCR(_ context.Context, img []byte, mime, _ string) (string, error) {
	f.calls++
	f.mime = mime
	return f.text, f.err
}

func TestVisionEngine(t *testing.T) {
	p := &Processor{}
	good := strings.Repeat("Handwritten note about the plumber visit on Tuesday afternoon. ", 3)
	fv := &fakeVision{text: good}
	e := visionEngine{p: p, c: fv, maxPages: 3}
	in := OCRInput{Src: testImage(t), Image: true, Languages: "eng", Work: t.TempDir()}
	if err := e.Check(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	out, err := e.Recognize(context.Background(), in)
	if err != nil || out.Text == "" || out.Confidence < 0.5 || fv.mime != "image/png" {
		t.Fatalf("out = %+v err = %v mime = %s", out, err, fv.mime)
	}

	in.ExcludeAI = true
	if err := e.Check(context.Background(), in); err == nil || !strings.Contains(err.Error(), "excluded") {
		t.Fatalf("excluded document must be refused, got %v", err)
	}
	in.ExcludeAI = false
	fv.ready = errors.New("AI is turned off")
	if err := e.Check(context.Background(), in); err == nil {
		t.Fatal("not-ready model must be reported")
	}
	if err := (visionEngine{p: p}).Check(context.Background(), in); err == nil {
		t.Fatal("missing client must be reported")
	}

	fv.ready, fv.text = nil, "   "
	if _, err := e.Recognize(context.Background(), in); err == nil {
		t.Fatal("empty transcription must be an error so the chain falls back")
	}
	fv.text, fv.err = good, errors.New("rate limited")
	if _, err := e.Recognize(context.Background(), in); err == nil || !strings.Contains(err.Error(), "page 1") {
		t.Fatalf("err = %v", err)
	}
}

func TestRemoteEngineContract(t *testing.T) {
	var gotAuth, gotLang, gotName string
	var gotSize int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method %s", r.Method)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %v", err)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		gotLang = r.FormValue("languages")
		f, h, err := r.FormFile("file")
		if err != nil {
			t.Errorf("file: %v", err)
			return
		}
		b, _ := io.ReadAll(f)
		gotSize, gotName = len(b), h.Filename
		_ = json.NewEncoder(w).Encode(map[string]any{"text": " remote text ", "confidence": 87})
	}))
	defer srv.Close()

	e := remoteEngine{url: srv.URL, token: func(context.Context) string { return "s3cret" }}
	in := OCRInput{Src: testImage(t), Image: true, Languages: "eng+deu"}
	out, err := e.Recognize(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "remote text" || out.Confidence != 0.87 {
		t.Fatalf("out = %+v (a percentage confidence should be scaled)", out)
	}
	if gotAuth != "Bearer s3cret" || gotLang != "eng+deu" || gotName != "scan.png" || gotSize == 0 {
		t.Fatalf("request: auth=%q lang=%q name=%q size=%d", gotAuth, gotLang, gotName, gotSize)
	}

	in.ExcludeAI = true
	if err := e.Check(context.Background(), in); err == nil {
		t.Fatal("excluded document must not be sent away")
	}
	in.ExcludeAI = false
	e.allow = func(context.Context, string) error { return errors.New("local-only") }
	if err := e.Check(context.Background(), in); err == nil {
		t.Fatal("allow hook must be able to refuse")
	}
	if err := (remoteEngine{}).Check(context.Background(), in); err == nil {
		t.Fatal("no address must be reported")
	}
}

func TestRemoteEngineErrors(t *testing.T) {
	status, body := 200, `{"text":"x"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	e := remoteEngine{url: srv.URL}
	in := OCRInput{Src: testImage(t), Image: true}
	for _, c := range []struct {
		status int
		body   string
	}{{500, "oops"}, {200, "not json"}, {200, `{"text":"  "}`}} {
		status, body = c.status, c.body
		if _, err := e.Recognize(context.Background(), in); err == nil {
			t.Errorf("%d %q should fail", c.status, c.body)
		}
	}
	// Missing confidence is accepted as unknown.
	status, body = 200, `{"text":"fine"}`
	out, err := e.Recognize(context.Background(), in)
	if err != nil || out.Confidence >= 0 {
		t.Fatalf("out = %+v err = %v", out, err)
	}
}

func routingProcessor(t *testing.T, vc VisionClient) *Processor {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "crate.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	p := &Processor{store: st, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	p.SetOCRBackends(OCRBackends{Vision: vc})
	return p
}

func TestRouteOCRUsesVisionWhenLocalToolsAreMissing(t *testing.T) {
	ctx := context.Background()
	text := strings.Repeat("Quarterly statement, closing balance 1204.50 USD, see page two. ", 3)
	p := routingProcessor(t, &fakeVision{text: text})
	if err := p.store.PatchSettings(ctx, map[string]json.RawMessage{SettingEngines: json.RawMessage(`["ocrmypdf","vision"]`)}); err != nil {
		t.Fatal(err)
	}
	var logs []string
	plog := func(level, stage, msg string) { logs = append(logs, level+": "+msg) }
	img := testImage(t)
	archive, got, override := p.routeOCR(ctx, p.log, false, img, kindImage, ocrSettings{Languages: "eng", Mode: "skip"}, t.TempDir(), plog)
	if got != strings.TrimSpace(text) || archive != "" || !override {
		t.Fatalf("archive=%q text=%q override=%v logs=%v", archive, got, override, logs)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "ocrmypdf skipped") || !strings.Contains(joined, "vision used") {
		t.Fatalf("logs = %v", logs)
	}

	// An excluded document never reaches the model.
	vc := &fakeVision{text: text}
	p.SetOCRBackends(OCRBackends{Vision: vc})
	_, got, override = p.routeOCR(ctx, p.log, true, img, kindImage, ocrSettings{Languages: "eng", Mode: "skip"}, t.TempDir(), plog)
	if got != "" || override || vc.calls != 0 {
		t.Fatalf("excluded doc: text=%q override=%v calls=%d", got, override, vc.calls)
	}
}

func TestLoadOCRConfigDefaultsAndSaved(t *testing.T) {
	ctx := context.Background()
	p := routingProcessor(t, nil)
	cfg := LoadOCRConfig(ctx, p.store)
	if len(cfg.Engines) != 1 || cfg.Engines[0] != EngineOCRmyPDF || cfg.MinConfidence != defaultMinConfidence {
		t.Fatalf("default = %+v", cfg)
	}
	if err := p.store.PatchSettings(ctx, map[string]json.RawMessage{
		SettingEngines:      json.RawMessage(`["vision","tesseract"]`),
		SettingEngineConfig: json.RawMessage(`{"minConfidence":0.7,"remoteUrl":" http://x.local/ocr ","visionMaxPages":2}`),
	}); err != nil {
		t.Fatal(err)
	}
	cfg = LoadOCRConfig(ctx, p.store)
	if strings.Join(cfg.Engines, ",") != "vision,ocrmypdf" || cfg.MinConfidence != 0.7 || cfg.RemoteURL != "http://x.local/ocr" || cfg.VisionMaxPages != 2 {
		t.Fatalf("saved = %+v", cfg)
	}
	// Garbage falls back to defaults instead of breaking ingestion.
	_ = p.store.PatchSettings(ctx, map[string]json.RawMessage{SettingEngines: json.RawMessage(`["nope"]`)})
	if cfg = LoadOCRConfig(ctx, p.store); len(cfg.Engines) != 1 || cfg.Engines[0] != EngineOCRmyPDF {
		t.Fatalf("bad chain should fall back, got %+v", cfg)
	}
}
