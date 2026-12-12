package updates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/sysconf"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v1.2.0", "v1.1.9", true}, {"1.2.0", "1.2.0", false}, {"v1.10.0", "v1.9.0", true},
		{"v1.2.0", "v1.2.0-rc1", true}, {"v1.2.0-rc1", "v1.2.0", false},
		{"v2.0.0", "dev", false}, {"v2.0.0", "dev+abc1234", false}, {"garbage", "v1.0.0", false},
		{"v1.2.3+meta", "v1.2.2", true},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestFeedURL(t *testing.T) {
	got, err := FeedURL("https://github.com/acme/crate/releases")
	if err != nil || got != "https://api.github.com/repos/acme/crate/releases/latest" {
		t.Fatalf("%q %v", got, err)
	}
	if got, _ := FeedURL("https://example.org/feed.json"); got != "https://example.org/feed.json" {
		t.Fatal(got)
	}
	for _, bad := range []string{"", "ftp://x/y", "https://github.com/onlyowner", "javascript:alert(1)"} {
		if _, err := FeedURL(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func newChecker(t *testing.T, src string, enabled bool, version string) *Checker {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c, err := New(ctx, Options{Store: st, Version: version, Source: src,
		Config: func() sysconf.UpdatesConfig { return sysconf.UpdatesConfig{Enabled: enabled} }})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCheckAndDismiss(t *testing.T) {
	var hits atomic.Int32
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		ua = r.Header.Get("User-Agent")
		w.Write([]byte(`{"tag_name":"v1.5.0","name":"Crate 1.5","html_url":"https://example.org/r/1.5","body":"notes","published_at":"2026-01-02T00:00:00Z"}`))
	}))
	defer srv.Close()
	ctx := context.Background()
	c := newChecker(t, srv.URL, true, "v1.4.0")
	if s := c.Status(); !s.Available || s.UpdateAvailable {
		t.Fatalf("before check: %+v", s)
	}
	if err := c.Check(ctx); err != nil {
		t.Fatal(err)
	}
	s := c.Status()
	if !s.UpdateAvailable || !s.Notice || s.Latest != "v1.5.0" || s.URL != "https://example.org/r/1.5" || s.Notes != "notes" {
		t.Fatalf("after check: %+v", s)
	}
	if ua != "crate-update-check" {
		t.Fatalf("user agent leaks information: %q", ua)
	}
	if err := c.Dismiss(ctx); err != nil {
		t.Fatal(err)
	}
	if s := c.Status(); s.Notice || !s.UpdateAvailable {
		t.Fatalf("after dismiss: %+v", s)
	}
	// State survives a restart.
	c2, _ := New(ctx, c.o)
	if c2.Status().Latest != "v1.5.0" {
		t.Fatal("state not persisted")
	}
}

func TestDisabledNeverContactsFeed(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	c := newChecker(t, srv.URL, false, "v1.0.0")
	if c.due() {
		t.Fatal("a disabled notifier must never be due")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	c.Start(ctx)
	if hits.Load() != 0 {
		t.Fatal("feed contacted while disabled")
	}
	if s := c.Status(); s.Notice {
		t.Fatal("notice shown while disabled")
	}
}

func TestHiddenWithoutSource(t *testing.T) {
	t.Setenv(EnvURL, "")
	c := newChecker(t, "", true, "v1.0.0")
	if c.Status().Available {
		t.Fatal("feature should be hidden without a source")
	}
	if err := c.Check(context.Background()); err == nil {
		t.Fatal("check without a source should fail")
	}
	t.Setenv(EnvURL, "https://github.com/fork/crate/releases")
	if !c.Status().Available {
		t.Fatal("env override ignored")
	}
}

func TestBadFeedRecordsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "nope", 500) }))
	defer srv.Close()
	c := newChecker(t, srv.URL, true, "v1.0.0")
	if err := c.Check(context.Background()); err == nil {
		t.Fatal("want error")
	}
	if s := c.Status(); s.Error == "" || s.UpdateAvailable {
		t.Fatalf("%+v", s)
	}
}
