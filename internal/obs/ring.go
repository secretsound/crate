// Package obs provides observability helpers: an in-memory log ring buffer,
// Prometheus text-format metrics and /proc based resource statistics.
package obs

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Entry is one captured log record.
type Entry struct {
	Seq   uint64    `json:"seq"`
	Time  time.Time `json:"time"`
	Level string    `json:"level"`
	Msg   string    `json:"msg"`
	Attrs string    `json:"attrs,omitempty"`

	level slog.Level
}

// Line renders the entry like the text log handler.
func (e Entry) Line() string {
	var b strings.Builder
	b.WriteString(e.Time.Format("2006-01-02T15:04:05.000Z07:00"))
	b.WriteByte(' ')
	b.WriteString(e.Level)
	b.WriteByte(' ')
	b.WriteString(e.Msg)
	if e.Attrs != "" {
		b.WriteByte(' ')
		b.WriteString(e.Attrs)
	}
	return b.String()
}

// Ring keeps the most recent log entries in memory.
type Ring struct {
	mu    sync.Mutex
	buf   []Entry
	start int // index of the oldest entry
	n     int
	seq   uint64
	subs  map[chan Entry]struct{}
}

// NewRing creates a buffer holding at most capacity entries.
func NewRing(capacity int) *Ring {
	if capacity < 1 {
		capacity = 1
	}
	return &Ring{buf: make([]Entry, capacity), subs: map[chan Entry]struct{}{}}
}

// Cap returns the capacity.
func (r *Ring) Cap() int { return len(r.buf) }

// Add appends an entry, evicting the oldest when full, and notifies followers.
func (r *Ring) Add(e Entry) Entry {
	r.mu.Lock()
	r.seq++
	e.Seq = r.seq
	if r.n < len(r.buf) {
		r.buf[(r.start+r.n)%len(r.buf)] = e
		r.n++
	} else {
		r.buf[r.start] = e
		r.start = (r.start + 1) % len(r.buf)
	}
	for ch := range r.subs {
		select {
		case ch <- e:
		default: // slow follower: drop rather than block logging
		}
	}
	r.mu.Unlock()
	return e
}

// Query selects entries with Seq > after, at or above minLevel and (when
// text is not empty) containing text case-insensitively, oldest first. When
// limit > 0 only the newest limit matches are returned.
func (r *Ring) Query(after uint64, minLevel slog.Level, text string, limit int) []Entry {
	text = strings.ToLower(strings.TrimSpace(text))
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Entry
	for i := 0; i < r.n; i++ {
		e := r.buf[(r.start+i)%len(r.buf)]
		if e.Seq <= after || !Match(e, minLevel, text) {
			continue
		}
		out = append(out, e)
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// Match reports whether e passes the level and (lower-case) text filters.
func Match(e Entry, minLevel slog.Level, text string) bool {
	if e.level < minLevel {
		return false
	}
	if text == "" {
		return true
	}
	return strings.Contains(strings.ToLower(e.Msg), text) || strings.Contains(strings.ToLower(e.Attrs), text)
}

// Subscribe returns a channel of new entries and a cancel function.
func (r *Ring) Subscribe() (<-chan Entry, func()) {
	ch := make(chan Entry, 256)
	r.mu.Lock()
	r.subs[ch] = struct{}{}
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		delete(r.subs, ch)
		r.mu.Unlock()
	}
}

// ParseLevel maps debug/info/warn/error (any case) to a slog level.
func ParseLevel(s string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, true
	case "", "info":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	}
	return slog.LevelInfo, false
}

// Handler returns a slog.Handler that forwards to next and records every
// record at Info and above (plus anything next itself accepts) in the ring.
func (r *Ring) Handler(next slog.Handler) slog.Handler { return &ringHandler{ring: r, next: next} }

type ringHandler struct {
	ring   *Ring
	next   slog.Handler
	attrs  []string // pre-rendered "k=v" from WithAttrs
	groups []string
}

func (h *ringHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= slog.LevelInfo || h.next.Enabled(ctx, l)
}

func (h *ringHandler) Handle(ctx context.Context, rec slog.Record) error {
	var parts []string
	parts = append(parts, h.attrs...)
	prefix := strings.Join(h.groups, ".")
	rec.Attrs(func(a slog.Attr) bool {
		parts = appendAttr(parts, prefix, a)
		return true
	})
	t := rec.Time
	if t.IsZero() {
		t = time.Now()
	}
	h.ring.Add(Entry{Time: t, Level: rec.Level.String(), Msg: rec.Message, Attrs: strings.Join(parts, " "), level: rec.Level})
	if h.next.Enabled(ctx, rec.Level) {
		return h.next.Handle(ctx, rec)
	}
	return nil
}

func (h *ringHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.attrs = append([]string(nil), h.attrs...)
	prefix := strings.Join(h.groups, ".")
	for _, a := range attrs {
		c.attrs = appendAttr(c.attrs, prefix, a)
	}
	c.next = h.next.WithAttrs(attrs)
	return &c
}

func (h *ringHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	c := *h
	c.groups = append(append([]string(nil), h.groups...), name)
	c.next = h.next.WithGroup(name)
	return &c
}

func appendAttr(parts []string, prefix string, a slog.Attr) []string {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return parts
	}
	key := a.Key
	if prefix != "" {
		key = prefix + "." + key
	}
	if a.Value.Kind() == slog.KindGroup {
		sub := key
		if a.Key == "" {
			sub = prefix
		}
		for _, ga := range a.Value.Group() {
			parts = appendAttr(parts, sub, ga)
		}
		return parts
	}
	v := a.Value.String()
	if v == "" || strings.ContainsAny(v, " \t\n\r\"=") {
		v = strconv.Quote(v)
	}
	return append(parts, key+"="+v)
}
