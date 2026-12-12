// Package updates is the opt-in update notifier. When an administrator turns
// it on, Crate asks the configured release feed (GitHub releases by default)
// for the latest release once a day and tells admins when it is newer than
// the running version. Nothing but the HTTP request itself is sent (no
// version, no instance identifier), and Crate never updates itself.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/sysconf"
)

// ReleaseURL is the default release source, set at build time with
//
//	-ldflags "-X github.com/crate-docs/crate/internal/updates.ReleaseURL=https://github.com/OWNER/REPO/releases"
//
// Forks override it at runtime with CRATE_UPDATE_URL. When neither is set the
// feature is hidden.
var ReleaseURL = ""

// EnvURL is the environment variable overriding ReleaseURL.
const EnvURL = "CRATE_UPDATE_URL"

// CheckInterval is how often the feed is read.
const CheckInterval = 24 * time.Hour

// State is what the last check found; it is persisted so restarts do not
// trigger extra requests.
type State struct {
	CheckedAt time.Time `json:"checkedAt"`
	Latest    string    `json:"latest"`
	URL       string    `json:"url"`
	Name      string    `json:"name"`
	Notes     string    `json:"notes,omitempty"`
	Published time.Time `json:"published"`
	Error     string    `json:"error,omitempty"`
	// Dismissed is the version whose notice an admin closed.
	Dismissed string `json:"dismissed,omitempty"`
}

// Status is returned to the UI.
type Status struct {
	// Available is false when no release source is configured; the UI hides
	// the feature entirely.
	Available bool   `json:"available"`
	Enabled   bool   `json:"enabled"`
	Source    string `json:"source"`
	Current   string `json:"current"`
	State
	// UpdateAvailable: Latest is newer than Current.
	UpdateAvailable bool `json:"updateAvailable"`
	// Notice: an update is available and has not been dismissed.
	Notice bool `json:"notice"`
}

// Options configure a Checker.
type Options struct {
	Store   *store.Store
	Config  func() sysconf.UpdatesConfig
	Version string
	Source  string // overrides the env/build-time source (tests)
	Client  *http.Client
	Log     *slog.Logger
	Now     func() time.Time
}

// Checker polls the feed.
type Checker struct {
	o     Options
	mu    sync.Mutex
	state State
}

// New creates a Checker and loads the saved state.
func New(ctx context.Context, o Options) (*Checker, error) {
	if o.Client == nil {
		o.Client = &http.Client{Timeout: 20 * time.Second}
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	c := &Checker{o: o}
	if _, err := sysconf.ReadJSON(ctx, o.Store, sysconf.KeyUpdate, &c.state); err != nil {
		return nil, err
	}
	return c, nil
}

// Source returns the feed URL to use ("" when none is configured).
func (c *Checker) Source() string {
	if c.o.Source != "" {
		return c.o.Source
	}
	if v := strings.TrimSpace(os.Getenv(EnvURL)); v != "" {
		return v
	}
	return ReleaseURL
}

// FeedURL converts a source into the JSON endpoint to request. A GitHub
// releases page (https://github.com/o/r/releases) becomes the API URL for the
// latest release; any other http(s) URL is used as is and must return the
// same JSON shape (tag_name, html_url, name, body, published_at).
func FeedURL(src string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(src))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", fmt.Errorf("invalid update source %q", src)
	}
	if strings.EqualFold(u.Host, "github.com") {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
			return "", fmt.Errorf("invalid GitHub repository URL %q", src)
		}
		return "https://api.github.com/repos/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git") + "/releases/latest", nil
	}
	return u.String(), nil
}

type release struct {
	Tag       string    `json:"tag_name"`
	Name      string    `json:"name"`
	URL       string    `json:"html_url"`
	Body      string    `json:"body"`
	Published time.Time `json:"published_at"`
	Draft     bool      `json:"draft"`
	Pre       bool      `json:"prerelease"`
}

// Status describes the current state for the UI.
func (c *Checker) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	src := c.Source()
	st := Status{Available: src != "", Source: src, Current: c.o.Version, State: c.state}
	if c.o.Config != nil {
		st.Enabled = c.o.Config().Enabled
	}
	st.UpdateAvailable = st.Latest != "" && Newer(st.Latest, c.o.Version)
	st.Notice = st.Enabled && st.UpdateAvailable && st.Dismissed != st.Latest
	return st
}

// Check reads the feed now and saves the result. It does nothing when the
// source is missing.
func (c *Checker) Check(ctx context.Context) error {
	src := c.Source()
	if src == "" {
		return errors.New("no release source is configured")
	}
	feed, err := FeedURL(src)
	if err != nil {
		return err
	}
	rel, err := c.fetch(ctx, feed)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.CheckedAt = c.o.Now()
	if err != nil {
		c.state.Error = err.Error()
	} else {
		c.state.Error = ""
		c.state.Latest, c.state.URL, c.state.Name = rel.Tag, rel.URL, rel.Name
		c.state.Notes, c.state.Published = truncate(rel.Body, 4000), rel.Published
	}
	if serr := sysconf.WriteJSON(ctx, c.o.Store, sysconf.KeyUpdate, c.state); serr != nil && err == nil {
		err = serr
	}
	return err
}

func (c *Checker) fetch(ctx context.Context, feed string) (*release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	if err != nil {
		return nil, err
	}
	// Only a generic user agent is sent: no version, no instance data.
	req.Header.Set("User-Agent", "crate-update-check")
	req.Header.Set("Accept", "application/vnd.github+json, application/json")
	resp, err := c.o.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release feed returned %s", resp.Status)
	}
	var rel release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("release feed: %w", err)
	}
	if rel.Tag == "" || rel.Draft {
		return nil, errors.New("release feed has no published release")
	}
	if rel.URL != "" {
		if u, err := url.Parse(rel.URL); err != nil || (u.Scheme != "https" && u.Scheme != "http") {
			rel.URL = "" // never hand the UI a javascript: link
		}
	}
	return &rel, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Dismiss hides the notice for the current latest version.
func (c *Checker) Dismiss(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.Dismissed = c.state.Latest
	return sysconf.WriteJSON(ctx, c.o.Store, sysconf.KeyUpdate, c.state)
}

// Start checks once a day while enabled until ctx ends.
func (c *Checker) Start(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if c.due() {
			if err := c.Check(ctx); err != nil && ctx.Err() == nil {
				c.o.Log.Info("update check failed", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (c *Checker) due() bool {
	if c.Source() == "" || c.o.Config == nil || !c.o.Config().Enabled {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.o.Now().Sub(c.state.CheckedAt) >= CheckInterval
}

// Newer reports whether version a is newer than b. Versions look like
// v1.2.3 or 1.2.3-rc1; a development build ("dev", empty) is never older than
// a release, so no notice is shown for it.
func Newer(a, b string) bool {
	pa, oka := parse(a)
	pb, okb := parse(b)
	if !oka || !okb {
		return false
	}
	for i := 0; i < 3; i++ {
		if pa.n[i] != pb.n[i] {
			return pa.n[i] > pb.n[i]
		}
	}
	// Same numbers: a release is newer than its own pre-release.
	return pa.pre == "" && pb.pre != ""
}

type ver struct {
	n   [3]int
	pre string
}

func parse(s string) (ver, bool) {
	var v ver
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		v.pre, s = s[i+1:], s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v.n[i] = n
	}
	return v, true
}
