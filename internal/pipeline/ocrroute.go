package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/crate-docs/crate/internal/store"
)

// Pluggable OCR. Which engine reads a document is a chain from settings:
// each engine is tried in order and the next one takes over when an engine
// is unavailable, fails, or returns text that looks poor. The default chain
// is only ocrmypdf (with tesseract for plain images), exactly as before.

// Engine ids used in the `ocrEngine` setting.
const (
	EngineOCRmyPDF = "ocrmypdf" // also covers tesseract for plain images
	EngineVision   = "vision"   // page images sent to the language model
	EngineRemote   = "remote"   // simple HTTP endpoint, see README
)

// Setting keys.
const (
	// SettingEngines holds the chain, e.g. ["ocrmypdf","vision","remote"].
	SettingEngines = "ocrEngine"
	// SettingEngineConfig holds OCRConfig minus the chain.
	SettingEngineConfig = "ocrEngineConfig"
	// RemoteSecretKey is the sealed bearer token for the remote endpoint.
	RemoteSecretKey = "ocr.secret.remote"
)

const (
	defaultMinConfidence  = 0.5
	defaultVisionMaxPages = 6
	maxVisionPages        = 30
	maxRemoteUpload       = 100 << 20
)

// OCRConfig is the routing configuration.
type OCRConfig struct {
	Engines []string `json:"engines"`
	// MinConfidence (0 to 1) is the text quality below which the next engine
	// is tried. Quality is judged from the text itself.
	MinConfidence  float64 `json:"minConfidence"`
	RemoteURL      string  `json:"remoteUrl"`
	VisionMaxPages int     `json:"visionMaxPages"`
}

// DefaultOCRConfig is the chain used when nothing is saved.
func DefaultOCRConfig() OCRConfig {
	return OCRConfig{Engines: []string{EngineOCRmyPDF}, MinConfidence: defaultMinConfidence, VisionMaxPages: defaultVisionMaxPages}
}

// NormalizeEngines validates engine ids, drops repeats and maps the
// "tesseract" alias to ocrmypdf.
func NormalizeEngines(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, e := range in {
		e = strings.ToLower(strings.TrimSpace(e))
		switch e {
		case "tesseract":
			e = EngineOCRmyPDF
		case EngineOCRmyPDF, EngineVision, EngineRemote:
		case "":
			continue
		default:
			return nil, fmt.Errorf("unknown OCR engine %q (use ocrmypdf, vision or remote)", e)
		}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("choose at least one OCR engine")
	}
	return out, nil
}

// Validate normalizes the config and checks cross-field rules.
func (c *OCRConfig) Validate() error {
	engines, err := NormalizeEngines(c.Engines)
	if err != nil {
		return err
	}
	c.Engines = engines
	if c.MinConfidence < 0 || c.MinConfidence > 1 {
		return errors.New("minConfidence must be between 0 and 1")
	}
	if c.VisionMaxPages <= 0 {
		c.VisionMaxPages = defaultVisionMaxPages
	}
	if c.VisionMaxPages > maxVisionPages {
		return fmt.Errorf("visionMaxPages can be at most %d", maxVisionPages)
	}
	c.RemoteURL = strings.TrimSpace(c.RemoteURL)
	if c.RemoteURL != "" {
		u, err := url.Parse(c.RemoteURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("remoteUrl must be an http:// or https:// address")
		}
	}
	if c.RemoteURL == "" {
		for _, e := range c.Engines {
			if e == EngineRemote {
				return errors.New("set the remote OCR endpoint address or remove that engine")
			}
		}
	}
	return nil
}

// LoadOCRConfig reads the routing settings, falling back to the defaults.
func LoadOCRConfig(ctx context.Context, st *store.Store) OCRConfig {
	cfg := DefaultOCRConfig()
	all, err := st.GetSettings(ctx)
	if err != nil {
		return cfg
	}
	if raw, ok := all[SettingEngines]; ok {
		var list []string
		var one string
		if json.Unmarshal(raw, &list) != nil {
			if json.Unmarshal(raw, &one) == nil {
				list = strings.Split(one, ",")
			}
		}
		if engines, err := NormalizeEngines(list); err == nil {
			cfg.Engines = engines
		}
	}
	if raw, ok := all[SettingEngineConfig]; ok {
		var extra struct {
			MinConfidence  *float64 `json:"minConfidence"`
			RemoteURL      string   `json:"remoteUrl"`
			VisionMaxPages int      `json:"visionMaxPages"`
		}
		if json.Unmarshal(raw, &extra) == nil {
			if extra.MinConfidence != nil && *extra.MinConfidence >= 0 && *extra.MinConfidence <= 1 {
				cfg.MinConfidence = *extra.MinConfidence
			}
			cfg.RemoteURL = strings.TrimSpace(extra.RemoteURL)
			if extra.VisionMaxPages > 0 && extra.VisionMaxPages <= maxVisionPages {
				cfg.VisionMaxPages = extra.VisionMaxPages
			}
		}
	}
	return cfg
}

// --- engine contract and chain ---

// OCRInput is what an engine receives.
type OCRInput struct {
	Src       string // local file: PDF or image
	Image     bool   // Src is an image, not a PDF
	Languages string // tesseract codes, e.g. eng+deu
	Mode      string // ocrMode: skip, redo, force
	Work      string // scratch directory
	// ExcludeAI is set for documents excluded from AI: engines that send
	// content to a model or another service must refuse.
	ExcludeAI bool
	// NeedConfidence asks the engine to judge its own output because a later
	// engine could take over. Engines may skip the work when false.
	NeedConfidence bool
}

// OCROutput is what an engine produced.
type OCROutput struct {
	// Archive is an OCRed PDF; empty for engines that only return text.
	Archive string
	// Text is the transcription. The ocrmypdf engine leaves it empty because
	// the pipeline reads the text layer from the archive.
	Text string
	// Confidence is 0 to 1, or negative when unknown (always accepted).
	Confidence float64
	// Note is a short detail for the processing log.
	Note string
}

// OCREngine is one way of reading a document.
type OCREngine interface {
	Name() string
	// Check returns nil when the engine can run now, else the reason it cannot.
	Check(ctx context.Context, in OCRInput) error
	Recognize(ctx context.Context, in OCRInput) (OCROutput, error)
}

// OCRAttempt is one step of a chain run, for the processing log.
type OCRAttempt struct {
	Engine     string  `json:"engine"`
	Status     string  `json:"status"` // used, low, failed, skipped
	Detail     string  `json:"detail,omitempty"`
	Confidence float64 `json:"confidence"`
}

// OCRChainResult is the outcome of RunOCRChain.
type OCRChainResult struct {
	Archive    string
	Text       string
	Engine     string // engine whose text was chosen; "" when none worked
	Confidence float64
	Attempts   []OCRAttempt
}

// RunOCRChain tries engines in order. The first engine whose confidence is
// unknown or at least min wins. Low-confidence results are remembered; when
// no engine is good enough the best of them is used. An archive PDF from any
// engine is kept even if another engine supplied the text.
func RunOCRChain(ctx context.Context, engines []OCREngine, in OCRInput, min float64) OCRChainResult {
	var res OCRChainResult
	var best *OCROutput
	var bestName string
	firstArchive := ""
	for i, e := range engines {
		if ctx.Err() != nil {
			break
		}
		step := in
		step.NeedConfidence = i < len(engines)-1
		if err := e.Check(ctx, step); err != nil {
			res.Attempts = append(res.Attempts, OCRAttempt{Engine: e.Name(), Status: "skipped", Detail: err.Error(), Confidence: -1})
			continue
		}
		out, err := e.Recognize(ctx, step)
		if err != nil {
			res.Attempts = append(res.Attempts, OCRAttempt{Engine: e.Name(), Status: "failed", Detail: err.Error(), Confidence: -1})
			continue
		}
		if firstArchive == "" {
			firstArchive = out.Archive
		}
		if out.Confidence < 0 || out.Confidence >= min {
			res.Attempts = append(res.Attempts, OCRAttempt{Engine: e.Name(), Status: "used", Detail: out.Note, Confidence: out.Confidence})
			res.Engine, res.Text, res.Confidence = e.Name(), out.Text, out.Confidence
			res.Archive = out.Archive
			if res.Archive == "" {
				res.Archive = firstArchive
			}
			return res
		}
		res.Attempts = append(res.Attempts, OCRAttempt{Engine: e.Name(), Status: "low", Detail: out.Note, Confidence: out.Confidence})
		if best == nil || out.Confidence > best.Confidence {
			o := out
			best, bestName = &o, e.Name()
		}
	}
	if best != nil {
		res.Engine, res.Text, res.Confidence = bestName, best.Text, best.Confidence
		res.Archive = best.Archive
		if res.Archive == "" {
			res.Archive = firstArchive
		}
		for i := range res.Attempts {
			if res.Attempts[i].Engine == bestName && res.Attempts[i].Status == "low" {
				res.Attempts[i].Status = "used"
				res.Attempts[i].Detail = strings.TrimSpace("best available; " + res.Attempts[i].Detail)
			}
		}
	}
	return res
}

// TextQuality scores how much extracted text looks like real language, 0 to
// 1. It is deliberately language-neutral: the share of letters and digits,
// the share of word-shaped tokens, and how much text there is per page.
func TextQuality(text string, pages int) float64 {
	if pages < 1 {
		pages = 1
	}
	var runes, alnum int
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		runes++
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			alnum++
		}
	}
	if runes == 0 {
		return 0
	}
	tokens := strings.Fields(text)
	wordish := 0
	for _, t := range tokens {
		t = strings.TrimFunc(t, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) })
		n, letters, digits := 0, 0, 0
		for _, r := range t {
			n++
			switch {
			case unicode.IsLetter(r):
				letters++
			case unicode.IsDigit(r):
				digits++
			}
		}
		switch {
		case n == 0:
		case digits == n:
			wordish++
		case n >= 2 && n <= 30 && float64(letters+digits)/float64(n) >= 0.85 && letters > 0:
			wordish++
		}
	}
	wordFrac := float64(wordish) / float64(max(len(tokens), 1))
	density := float64(runes) / float64(pages*80)
	if density > 1 {
		density = 1
	}
	return (0.4*float64(alnum)/float64(runes) + 0.6*wordFrac) * density
}

// --- backends injected from main (the AI package) ---

// VisionClient reads one page image with the language model.
type VisionClient interface {
	VisionReady(ctx context.Context) error
	VisionOCR(ctx context.Context, img []byte, mime, languages string) (string, error)
}

// OCRBackends connect the optional engines. Everything may be nil.
type OCRBackends struct {
	Vision VisionClient
	// AllowRemote returns an error when a document must not go to url
	// (local-only mode).
	AllowRemote func(ctx context.Context, url string) error
	// RemoteToken returns the bearer token for the remote endpoint.
	RemoteToken func(ctx context.Context) string
	// VoiceToken returns the API key for the voice memo transcription endpoint.
	VoiceToken func(ctx context.Context) string
}

// SetOCRBackends installs the vision and remote engine helpers. Call before
// the queue runs.
func (p *Processor) SetOCRBackends(b OCRBackends) { p.backends = b }

// --- engines ---

type localEngine struct {
	p   *Processor
	log *slog.Logger
}

func (e localEngine) Name() string { return EngineOCRmyPDF }

func (e localEngine) Check(_ context.Context, in OCRInput) error {
	t := e.p.tools
	if t.OCRmyPDF == "" && !(in.Image && t.Tesseract != "") {
		return errors.New("ocrmypdf is not installed")
	}
	return nil
}

func (e localEngine) Recognize(ctx context.Context, in OCRInput) (OCROutput, error) {
	k := kindPDF
	if in.Image {
		k = kindImage
	}
	archive, text := e.p.ocr(ctx, e.log, in.Src, k, ocrSettings{Languages: in.Languages, Mode: in.Mode}, in.Work)
	if archive == "" && text == "" {
		return OCROutput{}, errors.New("ocrmypdf produced no output")
	}
	out := OCROutput{Archive: archive, Confidence: -1}
	if text != "" {
		out.Text = text
	}
	if in.NeedConfidence {
		judged, pages := text, 1
		if archive != "" {
			judged = e.p.pdfText(ctx, e.log, archive)
			if pc := e.p.pdfPageCount(ctx, archive); pc != nil {
				pages = *pc
			}
		}
		if e.p.tools.PDFToText != "" || text != "" {
			out.Confidence = TextQuality(judged, pages)
		}
	}
	return out, nil
}

type visionEngine struct {
	p        *Processor
	c        VisionClient
	maxPages int
}

func (e visionEngine) Name() string { return EngineVision }

func (e visionEngine) Check(ctx context.Context, in OCRInput) error {
	if e.c == nil {
		return errors.New("the language model is not available")
	}
	if in.ExcludeAI {
		return errors.New("document is excluded from AI")
	}
	if !in.Image && e.p.tools.PDFToPPM == "" {
		return errors.New("pdftoppm is not installed, cannot render pages")
	}
	return e.c.VisionReady(ctx)
}

var visionMIMEs = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true}

func (e visionEngine) Recognize(ctx context.Context, in OCRInput) (OCROutput, error) {
	type page struct {
		data []byte
		mime string
	}
	var pages []page
	note := ""
	if in.Image {
		b, err := os.ReadFile(in.Src)
		if err != nil {
			return OCROutput{}, err
		}
		mime := http.DetectContentType(b)
		if !visionMIMEs[mime] {
			return OCROutput{}, fmt.Errorf("the model cannot read %s images", mime)
		}
		pages = append(pages, page{b, mime})
	} else {
		total := 1
		if pc := e.p.pdfPageCount(ctx, in.Src); pc != nil {
			total = *pc
		}
		n := min(total, e.maxPages)
		if n < total {
			note = fmt.Sprintf("first %d of %d pages", n, total)
		}
		for i := 1; i <= n; i++ {
			prefix := filepath.Join(in.Work, "vision-"+strconv.Itoa(i))
			if _, err := run(ctx, 2*time.Minute, e.p.tools.PDFToPPM, "-jpeg", "-r", "130", "-f", strconv.Itoa(i), "-l", strconv.Itoa(i), "-singlefile", in.Src, prefix); err != nil {
				return OCROutput{}, err
			}
			b, err := os.ReadFile(prefix + ".jpg")
			if err != nil {
				return OCROutput{}, err
			}
			_ = os.Remove(prefix + ".jpg")
			pages = append(pages, page{b, "image/jpeg"})
		}
	}
	var parts []string
	for i, pg := range pages {
		txt, err := e.c.VisionOCR(ctx, pg.data, pg.mime, in.Languages)
		if err != nil {
			return OCROutput{}, fmt.Errorf("page %d: %w", i+1, err)
		}
		parts = append(parts, strings.TrimSpace(txt))
	}
	text := strings.TrimSpace(strings.Join(parts, "\n\n"))
	if text == "" {
		return OCROutput{}, errors.New("the model returned no text")
	}
	return OCROutput{Text: text, Confidence: TextQuality(text, len(pages)), Note: note}, nil
}

type remoteEngine struct {
	url    string
	allow  func(ctx context.Context, url string) error
	token  func(ctx context.Context) string
	client *http.Client
}

func (e remoteEngine) Name() string { return EngineRemote }

func (e remoteEngine) Check(ctx context.Context, in OCRInput) error {
	if e.url == "" {
		return errors.New("no remote OCR endpoint is set")
	}
	if in.ExcludeAI {
		return errors.New("document is excluded from AI")
	}
	if e.allow != nil {
		return e.allow(ctx, e.url)
	}
	return nil
}

// Recognize sends the file to the endpoint. The contract: multipart/form-data
// POST with `file` (the PDF or image) and `languages` (tesseract codes such
// as eng+deu), optional `Authorization: Bearer <token>`. A 200 reply is JSON
// {"text": "...", "confidence": 0.0-1.0} where confidence is optional.
func (e remoteEngine) Recognize(ctx context.Context, in OCRInput) (OCROutput, error) {
	fi, err := os.Stat(in.Src)
	if err != nil {
		return OCROutput{}, err
	}
	if fi.Size() > maxRemoteUpload {
		return OCROutput{}, errors.New("file is too large for the remote OCR endpoint")
	}
	f, err := os.Open(in.Src)
	if err != nil {
		return OCROutput{}, err
	}
	defer f.Close()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filepath.Base(in.Src))
	if err != nil {
		return OCROutput{}, err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return OCROutput{}, err
	}
	_ = mw.WriteField("languages", in.Languages)
	if err := mw.Close(); err != nil {
		return OCROutput{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.url, &body)
	if err != nil {
		return OCROutput{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	if e.token != nil {
		if t := e.token(ctx); t != "" {
			req.Header.Set("Authorization", "Bearer "+t)
		}
	}
	c := e.client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return OCROutput{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return OCROutput{}, err
	}
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return OCROutput{}, fmt.Errorf("endpoint returned HTTP %d %s", resp.StatusCode, msg)
	}
	var reply struct {
		Text       string   `json:"text"`
		Confidence *float64 `json:"confidence"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return OCROutput{}, errors.New("endpoint did not return JSON with a text field")
	}
	text := strings.TrimSpace(reply.Text)
	if text == "" {
		return OCROutput{}, errors.New("endpoint returned no text")
	}
	out := OCROutput{Text: text, Confidence: -1}
	if reply.Confidence != nil {
		c := *reply.Confidence
		if c > 1 && c <= 100 {
			c /= 100
		}
		if c >= 0 && c <= 1 {
			out.Confidence = c
		}
	}
	return out, nil
}

// buildEngines turns the chain ids into engines. The local engine is always
// the last resort so a misconfigured chain never leaves a document unread.
func (p *Processor) buildEngines(cfg OCRConfig, log *slog.Logger) []OCREngine {
	local := localEngine{p: p, log: log}
	var out []OCREngine
	hasLocal := false
	for _, id := range cfg.Engines {
		switch id {
		case EngineOCRmyPDF:
			out = append(out, local)
			hasLocal = true
		case EngineVision:
			out = append(out, visionEngine{p: p, c: p.backends.Vision, maxPages: cfg.VisionMaxPages})
		case EngineRemote:
			out = append(out, remoteEngine{url: cfg.RemoteURL, allow: p.backends.AllowRemote, token: p.backends.RemoteToken})
		}
	}
	if !hasLocal {
		out = append(out, local)
	}
	return out
}

// routeOCR replaces the direct ocrmypdf call. With the default chain it is
// exactly p.ocr. override reports that text came from another engine and
// should replace text extracted from the file itself.
func (p *Processor) routeOCR(ctx context.Context, log *slog.Logger, docExcluded bool, src string, k kind, s ocrSettings, work string, plog func(level, stage, msg string)) (archive, text string, override bool) {
	cfg := LoadOCRConfig(ctx, p.store)
	if s.Mode == "off" || (len(cfg.Engines) == 1 && cfg.Engines[0] == EngineOCRmyPDF) {
		a, t := p.ocr(ctx, log, src, k, s, work)
		return a, t, false
	}
	in := OCRInput{Src: src, Image: k == kindImage, Languages: s.Languages, Mode: s.Mode, Work: work, ExcludeAI: docExcluded}
	res := RunOCRChain(ctx, p.buildEngines(cfg, log), in, cfg.MinConfidence)
	for _, a := range res.Attempts {
		level, msg := "info", ""
		switch a.Status {
		case "skipped":
			msg = fmt.Sprintf("OCR engine %s skipped: %s", a.Engine, a.Detail)
		case "failed":
			level, msg = "warn", fmt.Sprintf("OCR engine %s failed: %s", a.Engine, a.Detail)
		case "low":
			msg = fmt.Sprintf("OCR engine %s text quality %.2f is below %.2f; trying the next engine", a.Engine, a.Confidence, cfg.MinConfidence)
		case "used":
			msg = fmt.Sprintf("OCR engine %s used", a.Engine)
			if a.Confidence >= 0 {
				msg += fmt.Sprintf(" (text quality %.2f)", a.Confidence)
			}
			if a.Detail != "" {
				msg += ": " + a.Detail
			}
		}
		plog(level, "ocr", msg)
	}
	return res.Archive, res.Text, res.Engine != "" && res.Engine != EngineOCRmyPDF
}
