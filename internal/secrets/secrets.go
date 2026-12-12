// Package secrets encrypts small values (passwords, OAuth tokens) before
// they are stored in the database. The key comes from CRATE_SECRET_KEY or
// is generated once into $DATA/secret.key.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

const prefix = "v1:"

var (
	loadedMu sync.Mutex
	loaded   []*Box
)

// ReloadAll re-reads the key for every Box created by Load, so a restore
// that replaced secret.key takes effect without a restart.
func ReloadAll(dataDir string) error {
	loadedMu.Lock()
	defer loadedMu.Unlock()
	if len(loaded) == 0 {
		return nil
	}
	nb, err := load(dataDir)
	if err != nil {
		return err
	}
	for _, b := range loaded {
		b.a.Store(nb.a.Load())
	}
	return nil
}

func remember(b *Box) {
	loadedMu.Lock()
	loaded = append(loaded, b)
	loadedMu.Unlock()
}

// Box seals and opens values with AES-256-GCM.
type Box struct{ a atomic.Pointer[cipher.AEAD] }

func (b *Box) aead() cipher.AEAD { return *b.a.Load() }

// New returns a Box for a 32-byte key.
func New(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secret key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	bx := &Box{}
	bx.a.Store(&aead)
	return bx, nil
}

// Load reads the key from CRATE_SECRET_KEY (hex or base64) or from
// dataDir/secret.key, creating that file on first use.
func Load(dataDir string) (*Box, error) {
	b, err := load(dataDir)
	if err != nil {
		return nil, err
	}
	remember(b)
	return b, nil
}

func load(dataDir string) (*Box, error) {
	if env := strings.TrimSpace(os.Getenv("CRATE_SECRET_KEY")); env != "" {
		key, err := decodeKey(env)
		if err != nil {
			return nil, fmt.Errorf("CRATE_SECRET_KEY: %w", err)
		}
		return New(key)
	}
	path := filepath.Join(dataDir, "secret.key")
	if b, err := os.ReadFile(path); err == nil {
		key, err := decodeKey(strings.TrimSpace(string(b)))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return New(key)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return load(dataDir) // created concurrently
	}
	if err != nil {
		return nil, err
	}
	_, werr := f.WriteString(hex.EncodeToString(key) + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return nil, werr
	}
	return New(key)
}

// Reload re-reads the key (after a restore replaced secret.key) and starts
// using it. Values sealed with the previous key become unreadable.
func (b *Box) Reload(dataDir string) error {
	nb, err := load(dataDir)
	if err != nil {
		return err
	}
	b.a.Store(nb.a.Load())
	return nil
}

func decodeKey(s string) ([]byte, error) {
	if b, err := hex.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, errors.New("expected 32 bytes encoded as hex or base64")
}

// Seal encrypts plain. An empty input seals to "".
func (b *Box) Seal(plain []byte) (string, error) {
	if len(plain) == 0 {
		return "", nil
	}
	nonce := make([]byte, b.aead().NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := b.aead().Seal(nonce, nonce, plain, nil)
	return prefix + base64.RawStdEncoding.EncodeToString(out), nil
}

// Open decrypts a value produced by Seal. "" opens to nil.
func (b *Box) Open(sealed string) ([]byte, error) {
	if sealed == "" {
		return nil, nil
	}
	rest, ok := strings.CutPrefix(sealed, prefix)
	if !ok {
		return nil, errors.New("unknown secret format")
	}
	raw, err := base64.RawStdEncoding.DecodeString(rest)
	if err != nil {
		return nil, err
	}
	ns := b.aead().NonceSize()
	if len(raw) < ns {
		return nil, errors.New("secret too short")
	}
	plain, err := b.aead().Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return nil, errors.New("cannot decrypt secret (was the secret key changed?)")
	}
	return plain, nil
}

// SealJSON marshals v and seals it.
func (b *Box) SealJSON(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return b.Seal(raw)
}

// OpenJSON opens sealed into v. An empty value leaves v unchanged.
func (b *Box) OpenJSON(sealed string, v any) error {
	raw, err := b.Open(sealed)
	if err != nil || raw == nil {
		return err
	}
	return json.Unmarshal(raw, v)
}
