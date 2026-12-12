// Package configio exports and imports Crate's configuration ("settings as
// code"): tags, folders, kinds, correspondents, people, custom fields,
// saved views and settings, as one portable JSON document. Entities are
// referenced by name rather than ID, so a file can be applied to another
// instance. Imports merge: existing entities (matched by name or key) are
// updated, missing ones created, nothing is deleted.
//
// Other packages contribute sections with RegisterProvider, typically
// from an init function:
//
//	func init() {
//		configio.RegisterProvider(func(st *store.Store) configio.Section {
//			return configio.Section{Name: "automations", Order: 80, Export: ..., Import: ...}
//		})
//	}
package configio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// FormatVersion is the version of the export document format.
const FormatVersion = 1

// Section is one exportable part of the configuration.
type Section struct {
	// Name is the key in the export document.
	Name string
	// Order controls import order; sections that reference others (e.g.
	// kind field templates) must import after them. Lower runs first.
	Order int
	// Export returns a JSON-serializable value.
	Export func(ctx context.Context) (any, error)
	// Import applies a previously exported value.
	Import func(ctx context.Context, raw json.RawMessage, ic *ImportContext) (Result, error)
}

// ImportContext carries per-import information.
type ImportContext struct {
	// UserID owns imported per-user items (saved views).
	UserID string
}

type userKey struct{}

// WithUser scopes per-user sections (saved views) of an export to userID.
func WithUser(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, userKey{}, userID)
}

// UserFrom returns the user set with WithUser.
func UserFrom(ctx context.Context) string {
	id, _ := ctx.Value(userKey{}).(string)
	return id
}

// Result counts what an import did.
type Result struct {
	Created  int      `json:"created"`
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
	Warnings []string `json:"warnings,omitempty"`
}

func (r *Result) warn(format string, args ...any) {
	r.Warnings = append(r.Warnings, fmt.Sprintf(format, args...))
}

// Document is the export file.
type Document struct {
	Format     string                     `json:"format"`
	Version    int                        `json:"version"`
	ExportedAt time.Time                  `json:"exportedAt"`
	Sections   map[string]json.RawMessage `json:"sections"`
}

// Provider builds a section bound to a store.
type Provider func(st *store.Store) Section

var (
	mu        sync.Mutex
	providers []Provider
)

// RegisterProvider adds a section to every registry created afterwards.
func RegisterProvider(p Provider) {
	mu.Lock()
	providers = append(providers, p)
	mu.Unlock()
}

// Registry holds the sections of one store.
type Registry struct {
	sections map[string]Section
}

// New returns a registry with the built-in sections and all registered
// providers.
func New(st *store.Store) *Registry {
	r := &Registry{sections: map[string]Section{}}
	for _, s := range builtins(st) {
		r.Register(s)
	}
	mu.Lock()
	ps := append([]Provider(nil), providers...)
	mu.Unlock()
	for _, p := range ps {
		r.Register(p(st))
	}
	return r
}

// Register adds or replaces a section.
func (r *Registry) Register(s Section) {
	if s.Name == "" || s.Export == nil {
		return
	}
	r.sections[s.Name] = s
}

// Names lists section names in import order.
func (r *Registry) Names() []string {
	list := make([]Section, 0, len(r.sections))
	for _, s := range r.sections {
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Order != list[j].Order {
			return list[i].Order < list[j].Order
		}
		return list[i].Name < list[j].Name
	})
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = s.Name
	}
	return out
}

func selected(only []string, name string) bool {
	if len(only) == 0 {
		return true
	}
	for _, o := range only {
		if o == name {
			return true
		}
	}
	return false
}

// Export builds an export document with the given sections (all if empty).
func (r *Registry) Export(ctx context.Context, only []string) (*Document, error) {
	doc := &Document{Format: "crate-config", Version: FormatVersion, ExportedAt: time.Now().UTC(), Sections: map[string]json.RawMessage{}}
	for _, name := range r.Names() {
		if !selected(only, name) {
			continue
		}
		v, err := r.sections[name].Export(ctx)
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", name, err)
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", name, err)
		}
		doc.Sections[name] = b
	}
	return doc, nil
}

// ErrFormat is returned for files that aren't Crate exports.
var ErrFormat = errors.New("not a Crate configuration export")

// Import applies an export document. Unknown sections are reported as
// warnings; a failing section stops the import (earlier sections stay
// applied, which is safe because imports are idempotent merges).
func (r *Registry) Import(ctx context.Context, doc *Document, only []string, ic *ImportContext) (map[string]Result, error) {
	if doc == nil || doc.Sections == nil || (doc.Format != "" && doc.Format != "crate-config") {
		return nil, ErrFormat
	}
	if doc.Version > FormatVersion {
		return nil, fmt.Errorf("%w: format version %d is newer than supported (%d)", ErrFormat, doc.Version, FormatVersion)
	}
	if ic == nil {
		ic = &ImportContext{}
	}
	out := map[string]Result{}
	for _, name := range r.Names() {
		raw, ok := doc.Sections[name]
		if !ok || !selected(only, name) {
			continue
		}
		s := r.sections[name]
		if s.Import == nil {
			out[name] = Result{Warnings: []string{"this section can't be imported"}}
			continue
		}
		res, err := s.Import(ctx, raw, ic)
		if err != nil {
			return out, fmt.Errorf("import %s: %w", name, err)
		}
		out[name] = res
	}
	for name := range doc.Sections {
		if _, ok := r.sections[name]; !ok && selected(only, name) {
			out[name] = Result{Warnings: []string{"unknown section ignored"}}
		}
	}
	return out, nil
}
