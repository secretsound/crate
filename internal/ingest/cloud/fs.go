package cloud

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"
	"sync"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/fs/config/obscure"
)

// trackingMap is a configmap.Mapper that records changes so refreshed
// OAuth tokens can be written back (encrypted) to the database.
type trackingMap struct {
	mu      sync.Mutex
	values  configmap.Simple
	changed map[string]string
}

func (t *trackingMap) Get(key string) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.values[key]
	return v, ok
}

func (t *trackingMap) Set(key, value string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.values[key] == value {
		return
	}
	t.values[key] = value
	if t.changed == nil {
		t.changed = map[string]string{}
	}
	t.changed[key] = value
}

func (t *trackingMap) Changed() map[string]string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.changed) == 0 {
		return nil
	}
	out := make(map[string]string, len(t.changed))
	for k, v := range t.changed {
		out[k] = v
	}
	t.changed = nil
	return out
}

// secretKeys are rclone options persisted in the encrypted secret.
var secretKeys = map[string]bool{"token": true, "client_secret": true, "pass": true, "secret_access_key": true, "key_pem": true}

// openFs builds an rclone Fs for the source rooted at sub (relative to the
// source's remote path when relative is true).
func (m *Manager) openFs(ctx context.Context, src *Source, root string) (fs.Fs, *trackingMap, error) {
	p := FindProvider(src.Provider)
	if p == nil {
		return nil, nil, fmt.Errorf("unknown provider %q", src.Provider)
	}
	ri, err := fs.Find(p.Backend)
	if err != nil {
		return nil, nil, fmt.Errorf("provider %s is not available in this build", p.Name)
	}
	sec, err := m.Repo.Secrets(src)
	if err != nil {
		return nil, nil, err
	}
	values := configmap.Simple{}
	for k, v := range src.Options {
		values[k] = v
	}
	for k, v := range sec {
		values[k] = v
	}
	for _, o := range ri.Options {
		if o.IsPassword {
			if v, ok := values[o.Name]; ok && v != "" {
				values[o.Name] = obscure.MustObscure(v)
			}
		}
	}
	if p.Backend == "s3" && values["provider"] == "" {
		values["provider"] = "AWS"
	}
	tm := &trackingMap{values: values}
	cm := fs.ConfigMap(ri.Prefix, ri.Options, "", nil)
	cm.ClearGetters(configmap.PriorityNormal)
	cm.AddGetter(tm, configmap.PriorityNormal)
	cm.ClearSetters()
	cm.AddSetter(tm)
	if p.Backend == "local" {
		root = "/" + strings.TrimPrefix(root, "/")
	}
	f, err := ri.NewFs(ctx, "crate-"+src.ID, root, cm)
	if err == fs.ErrorIsFile {
		return nil, nil, fmt.Errorf("%q is a file, not a folder", root)
	}
	if err != nil {
		return nil, nil, err
	}
	return f, tm, nil
}

// persistChanges saves options rclone changed (refreshed tokens).
func (m *Manager) persistChanges(ctx context.Context, src *Source, tm *trackingMap) {
	if tm == nil {
		return
	}
	changed := tm.Changed()
	if changed == nil {
		return
	}
	patch := map[string]string{}
	for k, v := range changed {
		if secretKeys[k] {
			patch[k] = v
		} else {
			src.Options[k] = v
		}
	}
	if err := m.Repo.Save(context.WithoutCancel(ctx), src, patch); err != nil {
		m.log.Warn("could not save refreshed cloud credentials", "source", src.Name, "err", err)
	}
}

// matcher implements include/exclude globs. "*" does not cross "/", "**"
// does. Patterns without a "/" match the file name only.
type matcher struct{ include, exclude []*regexp.Regexp }

var defaultExcludes = []string{".*", "Thumbs.db", "desktop.ini", "~$*", "*.tmp", "*.part"}

func newMatcher(include, exclude []string) *matcher {
	m := &matcher{}
	for _, p := range include {
		if re := globRegexp(p); re != nil {
			m.include = append(m.include, re)
		}
	}
	for _, p := range append(append([]string{}, defaultExcludes...), exclude...) {
		if re := globRegexp(p); re != nil {
			m.exclude = append(m.exclude, re)
		}
	}
	return m
}

func globRegexp(p string) *regexp.Regexp {
	p = strings.TrimSpace(p)
	if p == "" {
		return nil
	}
	anchored := strings.Contains(p, "/")
	p = strings.TrimPrefix(p, "/")
	var b strings.Builder
	b.WriteString("(?i)^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(p); i++ {
		switch c := p[i]; c {
		case '*':
			if i+1 < len(p) && p[i+1] == '*' {
				b.WriteString(".*")
				i++
				if i+1 < len(p) && p[i+1] == '/' {
					i++
					b.WriteString("/?")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}

func (m *matcher) Allowed(rel string) bool {
	for _, part := range strings.Split(path.Dir(rel), "/") {
		if strings.HasPrefix(part, ".") && part != "." {
			return false
		}
	}
	for _, re := range m.exclude {
		if re.MatchString(rel) {
			return false
		}
	}
	if len(m.include) == 0 {
		return true
	}
	for _, re := range m.include {
		if re.MatchString(rel) {
			return true
		}
	}
	return false
}
