package scanner

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/crate-docs/crate/internal/ingest/ingesttest"
	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/store"
)

const capsXML = `<?xml version="1.0" encoding="UTF-8"?>
<scan:ScannerCapabilities xmlns:scan="http://schemas.hp.com/imaging/escl/2011/05/03" xmlns:pwg="http://www.pwg.org/schemas/2010/12/sm">
  <pwg:Version>2.63</pwg:Version>
  <pwg:MakeAndModel>Acme OfficeJet 9000</pwg:MakeAndModel>
  <scan:UUID>1234</scan:UUID>
  <scan:Platen>
    <scan:PlatenInputCaps>
      <scan:MinWidth>16</scan:MinWidth><scan:MaxWidth>2550</scan:MaxWidth>
      <scan:MinHeight>16</scan:MinHeight><scan:MaxHeight>3507</scan:MaxHeight>
      <scan:SettingProfiles><scan:SettingProfile>
        <scan:ColorModes><scan:ColorMode>BlackAndWhite1</scan:ColorMode><scan:ColorMode>Grayscale8</scan:ColorMode><scan:ColorMode>RGB24</scan:ColorMode></scan:ColorModes>
        <scan:DocumentFormats><pwg:DocumentFormat>application/pdf</pwg:DocumentFormat><pwg:DocumentFormat>image/jpeg</pwg:DocumentFormat></scan:DocumentFormats>
        <scan:SupportedResolutions><scan:DiscreteResolutions>
          <scan:DiscreteResolution><scan:XResolution>200</scan:XResolution><scan:YResolution>200</scan:YResolution></scan:DiscreteResolution>
          <scan:DiscreteResolution><scan:XResolution>300</scan:XResolution><scan:YResolution>300</scan:YResolution></scan:DiscreteResolution>
          <scan:DiscreteResolution><scan:XResolution>600</scan:XResolution><scan:YResolution>600</scan:YResolution></scan:DiscreteResolution>
        </scan:DiscreteResolutions></scan:SupportedResolutions>
      </scan:SettingProfile></scan:SettingProfiles>
    </scan:PlatenInputCaps>
  </scan:Platen>
  <scan:Adf>
    <scan:AdfSimplexInputCaps>
      <scan:MaxWidth>2550</scan:MaxWidth><scan:MaxHeight>4200</scan:MaxHeight>
      <scan:SettingProfiles><scan:SettingProfile>
        <scan:ColorModes><scan:ColorMode>Grayscale8</scan:ColorMode><scan:ColorMode>RGB24</scan:ColorMode></scan:ColorModes>
        <scan:DocumentFormats><pwg:DocumentFormat>application/pdf</pwg:DocumentFormat></scan:DocumentFormats>
        <scan:SupportedResolutions><scan:ResolutionRange><scan:XResolutionRange><scan:Min>75</scan:Min><scan:Max>600</scan:Max><scan:Normal>300</scan:Normal><scan:Step>25</scan:Step></scan:XResolutionRange></scan:ResolutionRange></scan:SupportedResolutions>
      </scan:SettingProfile></scan:SettingProfiles>
    </scan:AdfSimplexInputCaps>
    %s
  </scan:Adf>
</scan:ScannerCapabilities>`

const duplexCaps = `<scan:AdfDuplexInputCaps><scan:MaxWidth>2550</scan:MaxWidth><scan:MaxHeight>4200</scan:MaxHeight>
<scan:SettingProfiles><scan:SettingProfile><scan:ColorModes><scan:ColorMode>RGB24</scan:ColorMode></scan:ColorModes>
<scan:DocumentFormats><pwg:DocumentFormat>application/pdf</pwg:DocumentFormat></scan:DocumentFormats></scan:SettingProfile></scan:SettingProfiles></scan:AdfDuplexInputCaps>`

// fakeScanner is an eSCL device. Each ScanJobs POST pops the next queued job.
type fakeScanner struct {
	t    *testing.T
	srv  *httptest.Server
	caps string

	mu         sync.Mutex
	queue      [][]fakePage // pages for upcoming jobs
	posted     []string     // ScanSettings bodies
	deleted    []string
	served     map[string]int
	busyOnce   bool // answer the first NextDocument with 503
	hang       bool // NextDocument blocks until the client goes away
	rejectPost int
	jobN       int
	jobs       map[string][]fakePage
}

type fakePage struct {
	data []byte
	ct   string
}

func newFake(t *testing.T, caps string) *fakeScanner {
	f := &fakeScanner{t: t, caps: caps, served: map[string]int{}, jobs: map[string][]fakePage{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /eSCL/ScannerCapabilities", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/xml")
		_, _ = io.WriteString(w, f.caps)
	})
	mux.HandleFunc("GET /eSCL/ScannerStatus", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<scan:ScannerStatus xmlns:scan="x" xmlns:pwg="y"><pwg:State>Idle</pwg:State><scan:AdfState>ScannerAdfLoaded</scan:AdfState></scan:ScannerStatus>`)
	})
	mux.HandleFunc("POST /eSCL/ScanJobs", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.posted = append(f.posted, string(body))
		if f.rejectPost != 0 {
			w.WriteHeader(f.rejectPost)
			return
		}
		if len(f.queue) == 0 {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.jobN++
		id := fmt.Sprintf("job-%d", f.jobN)
		f.jobs[id] = f.queue[0]
		f.queue = f.queue[1:]
		// Real devices announce an absolute URL on a host of their choosing.
		w.Header().Set("Location", "http://scanner.invalid/eSCL/ScanJobs/"+id)
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /eSCL/ScanJobs/{id}/NextDocument", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f.mu.Lock()
		if f.busyOnce {
			f.busyOnce = false
			f.mu.Unlock()
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		hang := f.hang
		pages := f.jobs[id]
		n := f.served[id]
		f.mu.Unlock()
		if hang {
			<-r.Context().Done()
			return
		}
		if n >= len(pages) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.mu.Lock()
		f.served[id]++
		f.mu.Unlock()
		w.Header().Set("Content-Type", pages[n].ct)
		_, _ = w.Write(pages[n].data)
	})
	mux.HandleFunc("DELETE /eSCL/ScanJobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.deleted = append(f.deleted, r.PathValue("id"))
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeScanner) address() string { return f.srv.URL + "/eSCL" }

func (f *fakeScanner) enqueue(pages ...fakePage) {
	f.mu.Lock()
	f.queue = append(f.queue, pages)
	f.mu.Unlock()
}

func (f *fakeScanner) lastPost() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.posted) == 0 {
		return ""
	}
	return f.posted[len(f.posted)-1]
}

func pdfPage(t *testing.T, text string) fakePage {
	t.Helper()
	p := filepath.Join(t.TempDir(), "p.pdf")
	if err := pdfops.TextToPDF(p, text); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return fakePage{data: b, ct: "application/pdf"}
}

func jpegPage(t *testing.T) fakePage {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 60))
	for x := 0; x < 40; x++ {
		for y := 0; y < 60; y++ {
			img.Set(x, y, color.RGBA{uint8(x * 6), uint8(y * 4), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return fakePage{data: buf.Bytes(), ct: "image/jpeg"}
}

type harness struct {
	env  *ingesttest.Env
	svc  *Service
	fake *fakeScanner
	sc   *Scanner
}

func setup(t *testing.T, caps string) *harness {
	t.Helper()
	env := ingesttest.New(t)
	svc := NewService(NewRepo(env.Store), env.Ingest, env.Log)
	svc.PollWait = 10 * time.Millisecond
	fake := newFake(t, caps)
	addr, c, err := svc.Probe(context.Background(), fake.address())
	if err != nil {
		t.Fatal(err)
	}
	sc, err := svc.Repo.CreateScanner(context.Background(), "Hallway MFP", addr, c)
	if err != nil {
		t.Fatal(err)
	}
	return &harness{env: env, svc: svc, fake: fake, sc: sc}
}

func (h *harness) profile(t *testing.T, p Profile) *Profile {
	t.Helper()
	p.ScannerID = h.sc.ID
	out, err := h.svc.Repo.CreateProfile(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (h *harness) wait(t *testing.T, id string, states ...string) Job {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		j, ok := h.svc.JobByID(id)
		if !ok {
			t.Fatal("job vanished")
		}
		for _, s := range states {
			if j.State == s {
				return j
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	j, _ := h.svc.JobByID(id)
	t.Fatalf("timed out waiting for %v; job = %+v", states, j)
	return j
}

func pageCount(t *testing.T, h *harness, docID string) int {
	t.Helper()
	d, err := h.env.Store.GetDocument(context.Background(), docID)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "o.pdf")
	if err := os.WriteFile(p, h.env.Content(t, d), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := pdfops.PageCount(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestParseCapabilities(t *testing.T) {
	c, err := ParseCapabilities([]byte(fmt.Sprintf(capsXML, duplexCaps)))
	if err != nil {
		t.Fatal(err)
	}
	if c.MakeAndModel != "Acme OfficeJet 9000" || c.Version != "2.63" || c.UUID != "1234" {
		t.Fatalf("identity: %+v", c)
	}
	if c.Platen == nil || c.Platen.MaxWidth != 2550 || c.Platen.MaxHeight != 3507 {
		t.Fatalf("platen: %+v", c.Platen)
	}
	if got := fmt.Sprint(c.Platen.Resolutions); got != "[200 300 600]" {
		t.Fatalf("discrete resolutions = %s", got)
	}
	if got := strings.Join(c.Platen.ColorModes, ","); got != "BlackAndWhite1,Grayscale8,RGB24" {
		t.Fatalf("color modes = %s", got)
	}
	if got := fmt.Sprint(c.Feeder.Resolutions); got != "[75 100 150 200 300 400 600]" {
		t.Fatalf("range resolutions = %s", got)
	}
	if c.FeederDuplex == nil || !contains(c.FeederDuplex.Formats, "application/pdf") {
		t.Fatalf("duplex: %+v", c.FeederDuplex)
	}
	c2, _ := ParseCapabilities([]byte(fmt.Sprintf(capsXML, "")))
	if c2.FeederDuplex != nil {
		t.Fatal("no duplex expected")
	}
	for _, bad := range []string{"", "<html>hi</html>", `<ScannerCapabilities></ScannerCapabilities>`, "not xml"} {
		if _, err := ParseCapabilities([]byte(bad)); err == nil {
			t.Fatalf("%q should not parse", bad)
		}
	}
}

func TestParseStatus(t *testing.T) {
	st, err := ParseStatus([]byte(`<scan:ScannerStatus xmlns:scan="a" xmlns:pwg="b"><pwg:State>Processing</pwg:State><scan:AdfState>ScannerAdfEmpty</scan:AdfState></scan:ScannerStatus>`))
	if err != nil || st.State != "Processing" || st.AdfState != "ScannerAdfEmpty" {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestNormalizeAddress(t *testing.T) {
	for in, want := range map[string]string{
		"192.168.1.5":                   "http://192.168.1.5/eSCL",
		"printer.local:8080":            "http://printer.local:8080/eSCL",
		"http://10.0.0.2/eSCL/":         "http://10.0.0.2/eSCL",
		"https://scan.lan:443":          "https://scan.lan:443/eSCL",
		"https://10.0.0.2/custom/path/": "https://10.0.0.2/custom/path",
		"  http://[fe80::1]:80/eSCL  ":  "http://[fe80::1]:80/eSCL",
	} {
		got, err := NormalizeAddress(in)
		if err != nil || got != want {
			t.Errorf("NormalizeAddress(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "   ", "ftp://host/eSCL", "http://user:pw@host/eSCL", "http://"} {
		if _, err := NormalizeAddress(bad); err == nil {
			t.Errorf("NormalizeAddress(%q) should fail", bad)
		}
	}
}

func TestSettingsXML(t *testing.T) {
	x := string(Settings{Input: InputFeeder, ColorMode: "RGB24", DPI: 300, Format: "application/pdf", Duplex: true, Width: 2550, Height: 3300}.Marshal())
	for _, want := range []string{
		`<pwg:InputSource>Feeder</pwg:InputSource>`, `<scan:ColorMode>RGB24</scan:ColorMode>`,
		`<scan:XResolution>300</scan:XResolution>`, `<pwg:DocumentFormat>application/pdf</pwg:DocumentFormat>`,
		`<scan:Duplex>true</scan:Duplex>`, `<pwg:Width>2550</pwg:Width>`, `<pwg:Height>3300</pwg:Height>`,
	} {
		if !strings.Contains(x, want) {
			t.Errorf("settings XML missing %s:\n%s", want, x)
		}
	}
	if strings.Contains(string(Settings{Input: InputPlaten, ColorMode: "RGB24", DPI: 300, Format: "image/jpeg"}.Marshal()), "Duplex") {
		t.Error("simplex settings must not mention Duplex")
	}
}

func TestColorAndResolutionFallbacks(t *testing.T) {
	if got := ColorModeFor("bw", []string{"Grayscale8", "RGB24"}); got != "Grayscale8" {
		t.Fatalf("bw fallback = %s", got)
	}
	if got := ColorModeFor("color", []string{"BlackAndWhite1"}); got != "BlackAndWhite1" {
		t.Fatalf("color fallback = %s", got)
	}
	if got := NearestResolution(300, []int{200, 600}); got != 200 {
		t.Fatalf("nearest = %d", got)
	}
	if got := NearestResolution(300, nil); got != 300 {
		t.Fatalf("no list = %d", got)
	}
}

func TestProbeStatusAndTLS(t *testing.T) {
	f := newFake(t, fmt.Sprintf(capsXML, ""))
	env := ingesttest.New(t)
	svc := NewService(NewRepo(env.Store), env.Ingest, env.Log)
	addr, caps, err := svc.Probe(context.Background(), strings.TrimPrefix(f.srv.URL, "http://"))
	if err != nil || addr != f.address() || caps.MakeAndModel == "" {
		t.Fatalf("probe: %q %+v %v", addr, caps, err)
	}
	st, err := NewClient(addr).Status(context.Background())
	if err != nil || st.State != "Idle" || st.AdfState != "ScannerAdfLoaded" {
		t.Fatalf("status: %+v %v", st, err)
	}

	// A web server that is not a scanner is rejected with a friendly error.
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "<html>router</html>") }))
	defer web.Close()
	if _, _, err := svc.Probe(context.Background(), web.URL); err == nil || !strings.Contains(err.Error(), "eSCL") {
		t.Fatalf("non-scanner err = %v", err)
	}
	// Self-signed https scanners work.
	tlsSrv := httptest.NewTLSServer(f.srv.Config.Handler)
	defer tlsSrv.Close()
	if _, _, err := svc.Probe(context.Background(), tlsSrv.URL+"/eSCL"); err != nil {
		t.Fatalf("self-signed https: %v", err)
	}
	// Unreachable.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := ln.Addr().String()
	ln.Close()
	if _, _, err := svc.Probe(context.Background(), dead); err == nil {
		t.Fatal("unreachable scanner should fail")
	}
}

func TestFlatbedScanIngestsDocument(t *testing.T) {
	h := setup(t, fmt.Sprintf(capsXML, ""))
	owner := (*string)(nil)
	p := h.profile(t, Profile{Name: "Flatbed", Source: SourceFlatbed, DPI: 300, ColorMode: "gray", Format: "pdf"})
	h.fake.enqueue(pdfPage(t, "hello flatbed"))

	job, err := h.svc.Start(context.Background(), p.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	job = h.wait(t, job.ID, StateDone, StateFailed)
	if job.State != StateDone || job.Pages != 1 || len(job.DocumentIDs) != 1 {
		t.Fatalf("job = %+v", job)
	}
	d, err := h.env.Store.GetDocument(context.Background(), job.DocumentIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != "scanner" || d.SourceDetail != "Hallway MFP" || d.MimeType != "application/pdf" || !strings.HasPrefix(d.Title, "Scan ") {
		t.Fatalf("doc = %+v", d)
	}
	post := h.fake.lastPost()
	for _, want := range []string{"<pwg:InputSource>Platen</pwg:InputSource>", "Grayscale8", "<scan:XResolution>300</scan:XResolution>", "application/pdf", "<pwg:Width>2550</pwg:Width>", "<pwg:Height>3507</pwg:Height>"} {
		if !strings.Contains(post, want) {
			t.Errorf("request missing %q:\n%s", want, post)
		}
	}
	// The job path ignores the host the device announced.
	if len(h.fake.deleted) != 1 {
		t.Fatalf("flatbed job should be closed on the scanner, deleted = %v", h.fake.deleted)
	}
	// The scan also refreshed the stored capabilities.
	got, _ := h.svc.Repo.GetScanner(context.Background(), h.sc.ID)
	if got.Capabilities == nil || got.Capabilities.MakeAndModel != "Acme OfficeJet 9000" {
		t.Fatalf("capabilities not stored: %+v", got.Capabilities)
	}
}

func TestADFMultiPageMergesAndRetriesBusy(t *testing.T) {
	h := setup(t, fmt.Sprintf(capsXML, ""))
	p := h.profile(t, Profile{Name: "Stack", Source: SourceADF, DPI: 150, ColorMode: "color", Format: "pdf",
		TagIDs: nil})
	h.fake.busyOnce = true
	h.fake.enqueue(pdfPage(t, "one"), pdfPage(t, "two"), pdfPage(t, "three"))
	job, err := h.svc.Start(context.Background(), p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	job = h.wait(t, job.ID, StateDone, StateFailed)
	if job.State != StateDone || job.Pages != 3 || len(job.DocumentIDs) != 1 {
		t.Fatalf("job = %+v", job)
	}
	if n := pageCount(t, h, job.DocumentIDs[0]); n != 3 {
		t.Fatalf("pages in document = %d", n)
	}
	post := h.fake.lastPost()
	if !strings.Contains(post, "Feeder") || strings.Contains(post, "Duplex") {
		t.Fatalf("simplex ADF request:\n%s", post)
	}
	if len(h.fake.deleted) != 0 {
		t.Fatalf("a finished feeder job needs no cancel: %v", h.fake.deleted)
	}
}

func TestNativeDuplexSendsDuplexFlag(t *testing.T) {
	h := setup(t, fmt.Sprintf(capsXML, duplexCaps))
	p := h.profile(t, Profile{Name: "Both sides", Source: SourceADF, Duplex: true, DPI: 300, ColorMode: "color", Format: "pdf"})
	h.fake.enqueue(pdfPage(t, "front"), pdfPage(t, "back"))
	job, _ := h.svc.Start(context.Background(), p.ID, nil)
	job = h.wait(t, job.ID, StateDone, StateFailed)
	if job.State != StateDone || pageCount(t, h, job.DocumentIDs[0]) != 2 {
		t.Fatalf("job = %+v", job)
	}
	if !strings.Contains(h.fake.lastPost(), "<scan:Duplex>true</scan:Duplex>") {
		t.Fatalf("duplex flag missing:\n%s", h.fake.lastPost())
	}
}

func TestManualDuplexCollatesAfterFlip(t *testing.T) {
	h := setup(t, fmt.Sprintf(capsXML, "")) // feeder is single-sided
	p := h.profile(t, Profile{Name: "Manual duplex", Source: SourceADF, Duplex: true, DPI: 300, ColorMode: "gray", Format: "pdf"})
	h.fake.enqueue(pdfPage(t, "f1"), pdfPage(t, "f2"))
	h.fake.enqueue(pdfPage(t, "b2"), pdfPage(t, "b1"))
	job, err := h.svc.Start(context.Background(), p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	job = h.wait(t, job.ID, StateFlip, StateFailed)
	if job.State != StateFlip || job.Pages != 2 || !strings.Contains(job.Message, "Turn the stack over") {
		t.Fatalf("expected the flip prompt: %+v", job)
	}
	if strings.Contains(h.fake.lastPost(), "Duplex") {
		t.Fatal("a single-sided feeder must not be asked for duplex")
	}
	if err := h.svc.Continue(job.ID); err != nil {
		t.Fatal(err)
	}
	job = h.wait(t, job.ID, StateDone, StateFailed)
	if job.State != StateDone || job.Pages != 4 || len(job.DocumentIDs) != 1 {
		t.Fatalf("job = %+v", job)
	}
	if n := pageCount(t, h, job.DocumentIDs[0]); n != 4 {
		t.Fatalf("collated pages = %d", n)
	}
	if err := h.svc.Continue(job.ID); !errorsIs(err, ErrNoJob) {
		t.Fatalf("continue after finishing = %v", err)
	}
}

func errorsIs(err, target error) bool {
	return err != nil && strings.Contains(err.Error(), target.Error())
}

func TestJPEGOnlyScannerIsWrappedIntoPDF(t *testing.T) {
	caps := strings.ReplaceAll(fmt.Sprintf(capsXML, ""), "<pwg:DocumentFormat>application/pdf</pwg:DocumentFormat>", "")
	h := setup(t, caps)
	p := h.profile(t, Profile{Name: "Photos to PDF", Source: SourceFlatbed, DPI: 300, ColorMode: "color", Format: "pdf"})
	h.fake.enqueue(jpegPage(t))
	job, _ := h.svc.Start(context.Background(), p.ID, nil)
	job = h.wait(t, job.ID, StateDone, StateFailed)
	if job.State != StateDone {
		t.Fatalf("job = %+v", job)
	}
	if !strings.Contains(h.fake.lastPost(), "image/jpeg") {
		t.Fatalf("should ask the scanner for JPEG:\n%s", h.fake.lastPost())
	}
	d, _ := h.env.Store.GetDocument(context.Background(), job.DocumentIDs[0])
	if d.MimeType != "application/pdf" || pageCount(t, h, d.ID) != 1 {
		t.Fatalf("doc = %+v", d)
	}
}

func TestJPEGProfileFilesOneDocumentPerPage(t *testing.T) {
	h := setup(t, fmt.Sprintf(capsXML, ""))
	p := h.profile(t, Profile{Name: "Photos", Source: SourceADF, DPI: 200, ColorMode: "color", Format: "jpeg"})
	a, b := jpegPage(t), jpegPage(t)
	b.data = append(b.data[:len(b.data)-2:len(b.data)-2], 0x00, 0x00, 0xFF, 0xD9) // different checksum
	h.fake.enqueue(a, b)
	job, _ := h.svc.Start(context.Background(), p.ID, nil)
	job = h.wait(t, job.ID, StateDone, StateFailed)
	if job.State != StateDone || len(job.DocumentIDs) != 2 {
		t.Fatalf("job = %+v", job)
	}
	d, _ := h.env.Store.GetDocument(context.Background(), job.DocumentIDs[1])
	if d.MimeType != "image/jpeg" || !strings.HasSuffix(d.Title, "(page 2)") {
		t.Fatalf("doc = %+v", d)
	}
}

func TestProfileDestinationAppliesToDocument(t *testing.T) {
	h := setup(t, fmt.Sprintf(capsXML, ""))
	ctx := context.Background()
	folder, err := h.env.Store.EnsureFolderPath(ctx, []string{"Scans"})
	if err != nil {
		t.Fatal(err)
	}
	tag, err := h.env.Store.CreateTag(ctx, "scanned", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	p := h.profile(t, Profile{Name: "Filed", Source: SourceFlatbed, FolderID: &folder.ID, TagIDs: []string{tag.ID}})
	h.fake.enqueue(pdfPage(t, "filed"))
	job, _ := h.svc.Start(ctx, p.ID, nil)
	job = h.wait(t, job.ID, StateDone, StateFailed)
	d, _ := h.env.Store.GetDocument(ctx, job.DocumentIDs[0])
	if d.FolderID == nil || *d.FolderID != folder.ID || len(d.TagIDs) != 1 || d.TagIDs[0] != tag.ID {
		t.Fatalf("destination not applied: %+v", d)
	}
}

func TestCancelAndBusyAndErrors(t *testing.T) {
	h := setup(t, fmt.Sprintf(capsXML, ""))
	p := h.profile(t, Profile{Name: "Stack", Source: SourceADF})

	// Empty feeder: the device answers 409 to the job.
	job, _ := h.svc.Start(context.Background(), p.ID, nil)
	job = h.wait(t, job.ID, StateFailed, StateDone)
	if job.State != StateFailed || !strings.Contains(job.Error, "paper is loaded") {
		t.Fatalf("empty feeder: %+v", job)
	}

	// A hanging scan can be canceled; the scanner is told, and a second
	// scan cannot start while the first runs.
	h.fake.hang = true
	h.fake.enqueue(pdfPage(t, "never"))
	job, _ = h.svc.Start(context.Background(), p.ID, nil)
	h.wait(t, job.ID, StateScanning)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h.fake.mu.Lock()
		started := h.fake.jobN > 0
		h.fake.mu.Unlock()
		if started {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := h.svc.Start(context.Background(), p.ID, nil); err != ErrJobActive {
		t.Fatalf("second start err = %v", err)
	}
	if err := h.svc.Cancel(job.ID); err != nil {
		t.Fatal(err)
	}
	job = h.wait(t, job.ID, StateCanceled, StateFailed, StateDone)
	if job.State != StateCanceled {
		t.Fatalf("job = %+v", job)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h.fake.mu.Lock()
		n := len(h.fake.deleted)
		h.fake.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(h.fake.deleted) != 1 {
		t.Fatalf("scanner was not told to cancel: %v", h.fake.deleted)
	}
	if len(h.env.Docs(t)) != 0 {
		t.Fatal("a canceled scan must not create documents")
	}
	if err := h.svc.Cancel("nope"); err != ErrNoJob {
		t.Fatalf("cancel unknown = %v", err)
	}
	if got := h.svc.Jobs(); len(got) != 2 || got[0].ID != job.ID {
		t.Fatalf("jobs newest first: %+v", got)
	}
}

func TestProfileValidationAndCascade(t *testing.T) {
	h := setup(t, fmt.Sprintf(capsXML, ""))
	ctx := context.Background()
	for name, p := range map[string]Profile{
		"no name":      {Source: SourceFlatbed},
		"bad source":   {Name: "x", Source: "tray"},
		"flatbed 2x":   {Name: "x", Source: SourceFlatbed, Duplex: true},
		"low dpi":      {Name: "x", DPI: 10},
		"huge dpi":     {Name: "x", DPI: 9600},
		"bad color":    {Name: "x", ColorMode: "neon"},
		"bad format":   {Name: "x", Format: "bmp"},
		"unknown scan": {Name: "x", ScannerID: "missing"},
	} {
		if p.ScannerID == "" {
			p.ScannerID = h.sc.ID
		}
		if _, err := h.svc.Repo.CreateProfile(ctx, p); err == nil || !strings.Contains(err.Error(), store.ErrInvalidInput.Error()) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	p := h.profile(t, Profile{Name: "Defaults"})
	if p.Source != SourceFlatbed || p.DPI != 300 || p.ColorMode != "color" || p.Format != "pdf" {
		t.Fatalf("defaults: %+v", p)
	}
	up, err := h.svc.Repo.UpdateProfile(ctx, p.ID, Profile{Name: "Renamed", Source: SourceADF, Duplex: true, DPI: 600, ColorMode: "bw", Format: "jpeg"})
	if err != nil || up.Name != "Renamed" || !up.Duplex || up.ScannerID != h.sc.ID {
		t.Fatalf("update: %+v %v", up, err)
	}
	if err := h.svc.Repo.DeleteScanner(ctx, h.sc.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := h.svc.Repo.ListProfiles(ctx, ""); len(list) != 0 {
		t.Fatalf("profiles should cascade: %+v", list)
	}
	if _, err := h.svc.Start(ctx, p.ID, nil); err == nil {
		t.Fatal("starting a deleted profile should fail")
	}
}

func TestAssembleMDNSRecords(t *testing.T) {
	rr := func(s string) dns.RR {
		r, err := dns.NewRR(s)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	found := Assemble([]dns.RR{
		rr(`_uscan._tcp.local. 120 IN PTR HP\032Office\032MFP._uscan._tcp.local.`),
		rr(`HP\032Office\032MFP._uscan._tcp.local. 120 IN SRV 0 0 8080 hp-office.local.`),
		rr(`HP\032Office\032MFP._uscan._tcp.local. 120 IN TXT "rs=eSCL" "ty=HP OfficeJet 9000"`),
		rr(`hp-office.local. 120 IN A 192.168.1.40`),
		rr(`_uscans._tcp.local. 120 IN PTR Secure._uscans._tcp.local.`),
		rr(`Secure._uscans._tcp.local. 120 IN SRV 0 0 443 secure.local.`),
		rr(`Secure._uscans._tcp.local. 120 IN TXT "rs=scan/escl"`),
		rr(`secure.local. 120 IN A 192.168.1.41`),
		rr(`_uscan._tcp.local. 120 IN PTR Incomplete._uscan._tcp.local.`), // no SRV/A: skipped
		rr(`_ipp._tcp.local. 120 IN PTR Printer._ipp._tcp.local.`),        // other service: ignored
	})
	if len(found) != 2 {
		t.Fatalf("found = %+v", found)
	}
	if found[0].Name != "HP Office MFP" || found[0].Address != "http://192.168.1.40:8080/eSCL" || found[0].Model != "HP OfficeJet 9000" {
		t.Fatalf("first = %+v", found[0])
	}
	if found[1].Address != "https://192.168.1.41:443/scan/escl" {
		t.Fatalf("second = %+v", found[1])
	}
}
