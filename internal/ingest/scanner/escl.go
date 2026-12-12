// Package scanner drives network scanners over eSCL (AirScan), a plain
// HTTP + XML protocol that most scanners and multifunction printers made
// since about 2013 speak. It needs no SANE or other native libraries.
//
// SANE is deliberately out of scope: it needs system drivers and a binary,
// which does not fit Crate's single-container setup. Scanners that only offer
// SANE or a vendor protocol can still use scan-to-folder (SMB, FTP, WebDAV).
package scanner

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	nsScan = "http://schemas.hp.com/imaging/escl/2011/05/03"
	nsPWG  = "http://www.pwg.org/schemas/2010/12/sm"
)

// Errors a scanner can report.
var (
	// ErrBusy means the scanner is processing another job.
	ErrBusy = errors.New("the scanner is busy")
	// ErrNotEScl means the address answered but is not an eSCL scanner.
	ErrNotEScl = errors.New("that address does not look like an eSCL (AirScan) scanner")
)

// Input sources as eSCL names them.
const (
	InputPlaten = "Platen"
	InputFeeder = "Feeder"
)

// InputCaps describes what one input (flatbed, feeder) can do. Sizes are in
// 1/300 inch, as eSCL reports them.
type InputCaps struct {
	MinWidth    int      `json:"minWidth"`
	MaxWidth    int      `json:"maxWidth"`
	MinHeight   int      `json:"minHeight"`
	MaxHeight   int      `json:"maxHeight"`
	ColorModes  []string `json:"colorModes"`
	Resolutions []int    `json:"resolutions"`
	Formats     []string `json:"formats"`
}

// Capabilities is what a scanner reports about itself.
type Capabilities struct {
	Version      string     `json:"version"`
	MakeAndModel string     `json:"makeAndModel"`
	UUID         string     `json:"uuid,omitempty"`
	AdminURI     string     `json:"adminUri,omitempty"`
	Platen       *InputCaps `json:"platen"`
	// Feeder is the simplex document feeder; FeederDuplex the duplex one.
	Feeder       *InputCaps `json:"feeder"`
	FeederDuplex *InputCaps `json:"feederDuplex"`
}

// Input returns the capabilities for a source ("flatbed" or "adf").
func (c *Capabilities) Input(source string, duplex bool) *InputCaps {
	if source == SourceFlatbed {
		return c.Platen
	}
	if duplex && c.FeederDuplex != nil {
		return c.FeederDuplex
	}
	if c.Feeder != nil {
		return c.Feeder
	}
	return c.FeederDuplex
}

type xmlInputCaps struct {
	MinWidth  int `xml:"MinWidth"`
	MaxWidth  int `xml:"MaxWidth"`
	MinHeight int `xml:"MinHeight"`
	MaxHeight int `xml:"MaxHeight"`
	// Some devices put these straight under the caps, others under profiles.
	DocumentFormats []string     `xml:"DocumentFormats>DocumentFormat"`
	DocumentExt     []string     `xml:"DocumentFormats>DocumentFormatExt"`
	ColorModes      []string     `xml:"ColorModes>ColorMode"`
	Profiles        []xmlProfile `xml:"SettingProfiles>SettingProfile"`
}

type xmlProfile struct {
	ColorModes      []string        `xml:"ColorModes>ColorMode"`
	DocumentFormats []string        `xml:"DocumentFormats>DocumentFormat"`
	DocumentExt     []string        `xml:"DocumentFormats>DocumentFormatExt"`
	Discrete        []int           `xml:"SupportedResolutions>DiscreteResolutions>DiscreteResolution>XResolution"`
	Ranges          []xmlResolRange `xml:"SupportedResolutions>ResolutionRange>XResolutionRange"`
}

type xmlResolRange struct {
	Min  int `xml:"Min"`
	Max  int `xml:"Max"`
	Step int `xml:"Step"`
}

type xmlCapabilities struct {
	XMLName      xml.Name      `xml:"ScannerCapabilities"`
	Version      string        `xml:"Version"`
	MakeAndModel string        `xml:"MakeAndModel"`
	UUID         string        `xml:"UUID"`
	AdminURI     string        `xml:"AdminURI"`
	Platen       *xmlInputCaps `xml:"Platen>PlatenInputCaps"`
	Simplex      *xmlInputCaps `xml:"Adf>AdfSimplexInputCaps"`
	Duplex       *xmlInputCaps `xml:"Adf>AdfDuplexInputCaps"`
}

// commonResolutions are offered when a scanner reports a continuous range.
var commonResolutions = []int{75, 100, 150, 200, 300, 400, 600, 1200}

func (x *xmlInputCaps) caps() *InputCaps {
	if x == nil {
		return nil
	}
	c := &InputCaps{
		MinWidth: x.MinWidth, MaxWidth: x.MaxWidth, MinHeight: x.MinHeight, MaxHeight: x.MaxHeight,
		ColorModes: []string{}, Resolutions: []int{}, Formats: []string{},
	}
	colors, formats, res := set[string]{}, set[string]{}, set[int]{}
	colors.add(x.ColorModes...)
	formats.add(x.DocumentFormats...)
	formats.add(x.DocumentExt...)
	for _, p := range x.Profiles {
		colors.add(p.ColorModes...)
		formats.add(p.DocumentFormats...)
		formats.add(p.DocumentExt...)
		res.add(p.Discrete...)
		for _, r := range p.Ranges {
			for _, v := range commonResolutions {
				if v >= r.Min && v <= r.Max {
					res.add(v)
				}
			}
		}
	}
	c.ColorModes = colors.sorted(func(a, b string) bool { return a < b })
	c.Formats = formats.sorted(func(a, b string) bool { return a < b })
	c.Resolutions = res.sorted(func(a, b int) bool { return a < b })
	return c
}

type set[T comparable] map[T]struct{}

func (s set[T]) add(vs ...T) {
	for _, v := range vs {
		var zero T
		if v != zero {
			s[v] = struct{}{}
		}
	}
}

func (s set[T]) sorted(less func(a, b T) bool) []T {
	out := make([]T, 0, len(s))
	for v := range s {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

// ParseCapabilities decodes a ScannerCapabilities document.
func ParseCapabilities(data []byte) (*Capabilities, error) {
	var x xmlCapabilities
	if err := xml.Unmarshal(data, &x); err != nil || x.XMLName.Local != "ScannerCapabilities" {
		return nil, ErrNotEScl
	}
	caps := &Capabilities{
		Version: strings.TrimSpace(x.Version), MakeAndModel: strings.TrimSpace(x.MakeAndModel),
		UUID: strings.TrimSpace(x.UUID), AdminURI: strings.TrimSpace(x.AdminURI),
		Platen: x.Platen.caps(), Feeder: x.Simplex.caps(), FeederDuplex: x.Duplex.caps(),
	}
	if caps.Platen == nil && caps.Feeder == nil && caps.FeederDuplex == nil {
		return nil, fmt.Errorf("%w: it reports no flatbed or feeder", ErrNotEScl)
	}
	return caps, nil
}

// Status is the scanner's state, from ScannerStatus.
type Status struct {
	// State is Idle, Processing, Testing, Stopped or Down.
	State string `json:"state"`
	// AdfState is e.g. ScannerAdfLoaded, ScannerAdfEmpty, ScannerAdfJam.
	AdfState string `json:"adfState,omitempty"`
}

type xmlStatus struct {
	XMLName  xml.Name `xml:"ScannerStatus"`
	State    string   `xml:"State"`
	AdfState string   `xml:"AdfState"`
}

// ParseStatus decodes a ScannerStatus document.
func ParseStatus(data []byte) (*Status, error) {
	var x xmlStatus
	if err := xml.Unmarshal(data, &x); err != nil || x.XMLName.Local != "ScannerStatus" {
		return nil, ErrNotEScl
	}
	return &Status{State: strings.TrimSpace(x.State), AdfState: strings.TrimSpace(x.AdfState)}, nil
}

// Settings is one scan job request.
type Settings struct {
	// Input is InputPlaten or InputFeeder.
	Input string
	// ColorMode is BlackAndWhite1, Grayscale8 or RGB24.
	ColorMode string
	DPI       int
	// Format is a MIME type: application/pdf or image/jpeg.
	Format string
	Duplex bool
	// Width and Height are the scan region in 1/300 inch.
	Width, Height int
}

// Marshal returns the ScanSettings XML.
func (s Settings) Marshal() []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	fmt.Fprintf(&b, `<scan:ScanSettings xmlns:scan="%s" xmlns:pwg="%s">`, nsScan, nsPWG)
	b.WriteString(`<pwg:Version>2.0</pwg:Version>`)
	if s.Width > 0 && s.Height > 0 {
		fmt.Fprintf(&b, `<pwg:ScanRegions><pwg:ScanRegion><pwg:ContentRegionUnits>escl:ThreeHundredthsOfInches</pwg:ContentRegionUnits>`+
			`<pwg:XOffset>0</pwg:XOffset><pwg:YOffset>0</pwg:YOffset><pwg:Width>%d</pwg:Width><pwg:Height>%d</pwg:Height></pwg:ScanRegion></pwg:ScanRegions>`,
			s.Width, s.Height)
	}
	fmt.Fprintf(&b, `<pwg:InputSource>%s</pwg:InputSource>`, xmlEscape(s.Input))
	fmt.Fprintf(&b, `<scan:ColorMode>%s</scan:ColorMode>`, xmlEscape(s.ColorMode))
	fmt.Fprintf(&b, `<scan:XResolution>%d</scan:XResolution><scan:YResolution>%d</scan:YResolution>`, s.DPI, s.DPI)
	fmt.Fprintf(&b, `<pwg:DocumentFormat>%s</pwg:DocumentFormat>`, xmlEscape(s.Format))
	if s.Duplex {
		b.WriteString(`<scan:Duplex>true</scan:Duplex>`)
	}
	b.WriteString(`</scan:ScanSettings>`)
	return b.Bytes()
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// NormalizeAddress turns what a person typed into the eSCL base URL:
// "192.168.1.5" and "printer.local:8080" become http://host[:port]/eSCL.
func NormalizeAddress(in string) (string, error) {
	in = strings.TrimSpace(in)
	if in == "" {
		return "", errors.New("enter the scanner's address, for example http://192.168.1.50/eSCL")
	}
	if !strings.Contains(in, "://") {
		in = "http://" + in
	}
	u, err := url.Parse(in)
	if err != nil || u.Hostname() == "" {
		return "", errors.New("that address is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("the address must start with http:// or https://")
	}
	if u.User != nil {
		return "", errors.New("do not put a username or password in the address")
	}
	path := strings.TrimRight(u.Path, "/")
	if path == "" {
		path = "/eSCL"
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: path}).String(), nil
}

// Client talks to one scanner.
type Client struct {
	Base string
	HTTP *http.Client
}

// NewClient returns a client for the scanner at base (see NormalizeAddress).
// Scanners use self-signed certificates on https, so certificate checks are
// skipped; the connection is to a device on the local network.
func NewClient(base string) *Client {
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10}, //nolint:gosec // LAN device with a self-signed certificate
		ResponseHeaderTimeout: 3 * time.Minute,                                                     // scanners answer NextDocument once a page is ready
		DisableKeepAlives:     true,
	}
	return &Client{Base: strings.TrimRight(base, "/"), HTTP: &http.Client{Transport: tr}}
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, contentType string) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rd)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("User-Agent", "Crate")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the scanner: %w", simplify(err))
	}
	return resp, nil
}

func simplify(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func readSmall(resp *http.Response) []byte {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return b
}

// Capabilities fetches and parses ScannerCapabilities.
func (c *Client) Capabilities(ctx context.Context) (*Capabilities, error) {
	resp, err := c.do(ctx, http.MethodGet, "/ScannerCapabilities", nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w (HTTP %d)", ErrNotEScl, resp.StatusCode)
	}
	return ParseCapabilities(readSmall(resp))
}

// Status fetches ScannerStatus.
func (c *Client) Status(ctx context.Context) (*Status, error) {
	resp, err := c.do(ctx, http.MethodGet, "/ScannerStatus", nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("scanner status: HTTP %d", resp.StatusCode)
	}
	return ParseStatus(readSmall(resp))
}

// StartJob creates a scan job and returns its path below the base URL.
func (c *Client) StartJob(ctx context.Context, s Settings) (string, error) {
	resp, err := c.do(ctx, http.MethodPost, "/ScanJobs", s.Marshal(), "text/xml")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusCreated, http.StatusOK, http.StatusAccepted:
	case http.StatusServiceUnavailable:
		return "", ErrBusy
	case http.StatusConflict:
		return "", errors.New("the scanner refused the job: check that paper is loaded, covers are closed and nobody else is scanning")
	case http.StatusBadRequest, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return "", fmt.Errorf("the scanner rejected these settings (HTTP %d); try a different resolution, color mode or format", resp.StatusCode)
	default:
		return "", fmt.Errorf("the scanner refused the job (HTTP %d)", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", errors.New("the scanner did not say where the job is")
	}
	return c.jobPath(loc)
}

// jobPath reduces the Location header (absolute URL or path) to a path under
// Base. Scanners often announce a different host or scheme than the one we
// reached them at, so only the path is trusted.
func (c *Client) jobPath(loc string) (string, error) {
	u, err := url.Parse(loc)
	if err != nil {
		return "", errors.New("the scanner sent an unusable job address")
	}
	base, _ := url.Parse(c.Base)
	p := strings.TrimRight(u.Path, "/")
	if !strings.HasPrefix(p, "/") {
		p = strings.TrimRight(base.Path, "/") + "/" + p
	}
	if rest, ok := strings.CutPrefix(p, strings.TrimRight(base.Path, "/")); ok && strings.HasPrefix(rest, "/") {
		return rest, nil
	}
	if i := strings.Index(p, "/ScanJobs/"); i >= 0 {
		return p[i:], nil
	}
	return "", errors.New("the scanner sent an unusable job address")
}

// Page is one document returned by NextDocument.
type Page struct {
	Data        []byte
	ContentType string
}

// maxPageBytes bounds one scanned page or PDF.
const maxPageBytes = 256 << 20

// NextDocument fetches the next scanned page. It returns (nil, nil) when the
// job has no more pages. A 503 (the scanner is still working) is retried.
func (c *Client) NextDocument(ctx context.Context, job string, wait time.Duration) (*Page, error) {
	deadline := time.Now().Add(2 * time.Minute)
	for {
		resp, err := c.do(ctx, http.MethodGet, job+"/NextDocument", nil, "")
		if err != nil {
			return nil, err
		}
		switch resp.StatusCode {
		case http.StatusOK:
			data, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
			ct := resp.Header.Get("Content-Type")
			resp.Body.Close()
			if err != nil {
				return nil, fmt.Errorf("reading the scanned page: %w", err)
			}
			if len(data) > maxPageBytes {
				return nil, errors.New("the scanned page is too large")
			}
			if i := strings.IndexByte(ct, ';'); i >= 0 {
				ct = ct[:i]
			}
			return &Page{Data: data, ContentType: strings.ToLower(strings.TrimSpace(ct))}, nil
		case http.StatusNotFound, http.StatusGone:
			resp.Body.Close()
			return nil, nil
		case http.StatusServiceUnavailable:
			resp.Body.Close()
			if time.Now().After(deadline) {
				return nil, ErrBusy
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		case http.StatusConflict:
			resp.Body.Close()
			return nil, errors.New("the scanner stopped the job: check for a paper jam or an open cover")
		default:
			resp.Body.Close()
			return nil, fmt.Errorf("the scanner failed while sending a page (HTTP %d)", resp.StatusCode)
		}
	}
}

// Cancel asks the scanner to cancel a job. Errors are not interesting: the
// job may already be finished.
func (c *Client) Cancel(ctx context.Context, job string) error {
	resp, err := c.do(ctx, http.MethodDelete, job, nil, "")
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// ColorModeFor maps a profile color name to the eSCL name, falling back to
// what the scanner supports.
func ColorModeFor(color string, supported []string) string {
	want := map[string]string{"color": "RGB24", "gray": "Grayscale8", "bw": "BlackAndWhite1"}[color]
	if want == "" {
		want = "RGB24"
	}
	if len(supported) == 0 {
		return want
	}
	for _, s := range supported {
		if s == want {
			return want
		}
	}
	// Prefer the closest richer mode, then anything.
	order := map[string][]string{
		"RGB24":          {"Grayscale8", "BlackAndWhite1"},
		"Grayscale8":     {"RGB24", "BlackAndWhite1"},
		"BlackAndWhite1": {"Grayscale8", "RGB24"},
	}[want]
	for _, o := range order {
		for _, s := range supported {
			if s == o {
				return o
			}
		}
	}
	return supported[0]
}

// NearestResolution picks the supported resolution closest to want.
func NearestResolution(want int, supported []int) int {
	if len(supported) == 0 {
		return want
	}
	best := supported[0]
	for _, r := range supported {
		if abs(r-want) < abs(best-want) {
			best = r
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
