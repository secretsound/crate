package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/fs/config/obscure"
	"github.com/rclone/rclone/fs/operations"

	// Backends used by backup targets. Registered here as well so the package
	// works without the cloud ingest package (tests, CLI).
	_ "github.com/rclone/rclone/backend/local"
	_ "github.com/rclone/rclone/backend/s3"
	_ "github.com/rclone/rclone/backend/sftp"

	"github.com/crate-docs/crate/internal/secrets"
)

// Target kinds.
const (
	TargetLocal  = "local"
	TargetS3     = "s3"
	TargetSFTP   = "sftp"
	TargetRemote = "remote" // an rclone remote configured under Sources → Cloud
)

// FileExt is the extension of backup files. The content is a single
// encrypted container (see crypt.go); restic and borg treat it as an opaque
// file, which is what you want for deduplicating off-site copies.
const FileExt = ".crbk"

const filePrefix = "crate-"

// TargetConfig says where backups are stored. Secrets are sealed with the
// secrets box and never returned to the browser.
type TargetConfig struct {
	Kind string `json:"kind"`
	// Dir is the folder: absolute for local, relative to the bucket/remote
	// root for the others.
	Dir string `json:"dir"`

	// S3-compatible.
	Provider        string `json:"provider,omitempty"` // AWS, Minio, Wasabi, Cloudflare, Other...
	Endpoint        string `json:"endpoint,omitempty"`
	Region          string `json:"region,omitempty"`
	Bucket          string `json:"bucket,omitempty"`
	AccessKey       string `json:"accessKey,omitempty"`
	SecretKeySealed string `json:"secretKeySealed,omitempty"`

	// SFTP.
	Host           string `json:"host,omitempty"`
	Port           int    `json:"port,omitempty"`
	User           string `json:"user,omitempty"`
	PasswordSealed string `json:"passwordSealed,omitempty"`
	KeyPEMSealed   string `json:"keyPemSealed,omitempty"`

	// RemoteID names a cloud source whose credentials are reused.
	RemoteID string `json:"remoteId,omitempty"`
}

// Validate checks required fields for the kind.
func (t TargetConfig) Validate() error {
	switch t.Kind {
	case TargetLocal:
		if strings.TrimSpace(t.Dir) == "" {
			return errors.New("choose a folder for local backups")
		}
	case TargetS3:
		if strings.TrimSpace(t.Bucket) == "" {
			return errors.New("S3 needs a bucket name")
		}
		if t.AccessKey == "" || t.SecretKeySealed == "" {
			return errors.New("S3 needs an access key and secret key")
		}
	case TargetSFTP:
		if strings.TrimSpace(t.Host) == "" || strings.TrimSpace(t.User) == "" {
			return errors.New("SFTP needs a host and user")
		}
		if t.PasswordSealed == "" && t.KeyPEMSealed == "" {
			return errors.New("SFTP needs a password or a private key")
		}
		if t.Port < 0 || t.Port > 65535 {
			return errors.New("SFTP port is out of range")
		}
	case TargetRemote:
		if t.RemoteID == "" {
			return errors.New("choose a cloud remote")
		}
	default:
		return fmt.Errorf("unknown backup target %q", t.Kind)
	}
	if strings.Contains(t.Dir, "..") && t.Kind != TargetLocal {
		return errors.New("folder must not contain ..")
	}
	return nil
}

// Label is a short human description for history rows.
func (t TargetConfig) Label() string {
	switch t.Kind {
	case TargetLocal:
		return "local: " + t.Dir
	case TargetS3:
		return "s3: " + path.Join(t.Bucket, t.Dir)
	case TargetSFTP:
		return "sftp: " + t.Host + ":" + t.Dir
	case TargetRemote:
		return "remote: " + path.Join(t.RemoteID, t.Dir)
	}
	return t.Kind
}

// RemoteOpener opens a folder on a configured cloud source.
type RemoteOpener func(ctx context.Context, id, sub string) (f fs.Fs, done func(), err error)

// Object is a stored backup file.
type Object struct {
	Name    string
	Size    int64
	ModTime time.Time
}

// Target is a place backups can be written to and read from.
type Target struct {
	f    fs.Fs
	done func()
}

// OpenTarget connects to the configured storage. Local folders are created.
func OpenTarget(ctx context.Context, c TargetConfig, box *secrets.Box, remote RemoteOpener) (*Target, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	open := func(backend, root string, values configmap.Simple) (*Target, error) {
		ri, err := fs.Find(backend)
		if err != nil {
			return nil, fmt.Errorf("%s is not available in this build", backend)
		}
		cm := fs.ConfigMap(ri.Prefix, ri.Options, "", nil)
		cm.ClearGetters(configmap.PriorityNormal)
		cm.AddGetter(values, configmap.PriorityNormal)
		f, err := ri.NewFs(ctx, "crate-backup", root, cm)
		if err != nil {
			return nil, err
		}
		return &Target{f: f}, nil
	}
	unseal := func(s string) (string, error) {
		if s == "" {
			return "", nil
		}
		if box == nil {
			return "", errors.New("secrets are unavailable")
		}
		b, err := box.Open(s)
		return string(b), err
	}
	switch c.Kind {
	case TargetLocal:
		dir, err := filepath.Abs(c.Dir)
		if err != nil {
			return nil, err
		}
		return open("local", dir, configmap.Simple{})
	case TargetS3:
		secret, err := unseal(c.SecretKeySealed)
		if err != nil {
			return nil, err
		}
		v := configmap.Simple{
			"provider": firstNonEmpty(c.Provider, "Other"), "access_key_id": c.AccessKey, "secret_access_key": secret,
			"endpoint": c.Endpoint, "region": c.Region, "no_check_bucket": "false",
		}
		return open("s3", path.Join(c.Bucket, c.Dir), v)
	case TargetSFTP:
		v := configmap.Simple{"host": c.Host, "user": c.User}
		if c.Port > 0 {
			v["port"] = fmt.Sprint(c.Port)
		}
		pw, err := unseal(c.PasswordSealed)
		if err != nil {
			return nil, err
		}
		if pw != "" {
			v["pass"] = obscure.MustObscure(pw)
		}
		key, err := unseal(c.KeyPEMSealed)
		if err != nil {
			return nil, err
		}
		if key != "" {
			v["key_pem"] = strings.ReplaceAll(key, "\n", `\n`)
		}
		return open("sftp", "/"+strings.TrimPrefix(c.Dir, "/"), v)
	case TargetRemote:
		if remote == nil {
			return nil, errors.New("cloud remotes are not available")
		}
		f, done, err := remote(ctx, c.RemoteID, c.Dir)
		if err != nil {
			return nil, err
		}
		return &Target{f: f, done: done}, nil
	}
	return nil, fmt.Errorf("unknown backup target %q", c.Kind)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Close releases the target (and saves refreshed OAuth tokens).
func (t *Target) Close() {
	if t.done != nil {
		t.done()
	}
}

// Name builds a backup file name for the time.
func Name(t time.Time) string { return filePrefix + t.UTC().Format("20060102-150405") + FileExt }

// IsBackupName reports whether name looks like one of our files.
func IsBackupName(name string) bool {
	return strings.HasPrefix(name, filePrefix) && strings.HasSuffix(name, FileExt) && !strings.ContainsAny(name, `/\`)
}

// Put streams r to a new object called name and returns its size.
func (t *Target) Put(ctx context.Context, name string, r io.Reader) (int64, error) {
	if !IsBackupName(name) {
		return 0, fmt.Errorf("bad backup name %q", name)
	}
	o, err := operations.Rcat(ctx, t.f, name, io.NopCloser(r), time.Now(), nil)
	if err != nil {
		return 0, err
	}
	return o.Size(), nil
}

// Get opens a stored backup for reading.
func (t *Target) Get(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	if !IsBackupName(name) {
		return nil, 0, fmt.Errorf("bad backup name %q", name)
	}
	o, err := t.f.NewObject(ctx, name)
	if err != nil {
		return nil, 0, err
	}
	rc, err := o.Open(ctx)
	return rc, o.Size(), err
}

// List returns the backup files, newest first.
func (t *Target) List(ctx context.Context) ([]Object, error) {
	entries, err := t.f.List(ctx, "")
	if err != nil {
		if errors.Is(err, fs.ErrorDirNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var out []Object
	for _, e := range entries {
		o, ok := e.(fs.Object)
		if !ok || !IsBackupName(path.Base(o.Remote())) {
			continue
		}
		out = append(out, Object{Name: path.Base(o.Remote()), Size: o.Size(), ModTime: o.ModTime(ctx)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// Delete removes a stored backup.
func (t *Target) Delete(ctx context.Context, name string) error {
	if !IsBackupName(name) {
		return fmt.Errorf("bad backup name %q", name)
	}
	o, err := t.f.NewObject(ctx, name)
	if err != nil {
		if errors.Is(err, fs.ErrorObjectNotFound) {
			return nil
		}
		return err
	}
	return o.Remove(ctx)
}

// Prune deletes all but the newest keep backups and returns the removed
// names. Names sort chronologically.
func (t *Target) Prune(ctx context.Context, keep int) ([]string, error) {
	if keep < 1 {
		keep = 1
	}
	list, err := t.List(ctx)
	if err != nil {
		return nil, err
	}
	var removed []string
	for i := keep; i < len(list); i++ {
		if err := t.Delete(ctx, list[i].Name); err != nil {
			return removed, err
		}
		removed = append(removed, list[i].Name)
	}
	return removed, nil
}
