// Package backup creates, stores, verifies and restores encrypted backups.
//
// A backup is one file: a tar archive (compressed with zstd or gzip) of a
// database snapshot, optional document files, the settings and the secret
// key, encrypted with a passphrase. The encrypted container is:
//
//	header (52 bytes, authenticated):
//	  "CRBK" | version(1) | compression(1) | kdf(1) | time(4) | memKiB(4) |
//	  threads(1) | salt(16) | noncePrefix(4) | keyCheck(16)
//	chunks, each:  final(1) | length(4, big endian) | AES-256-GCM ciphertext
//
// The key is Argon2id(passphrase, salt). Plaintext is split into 64 KiB
// chunks; the nonce is the 4-byte prefix plus a 64-bit chunk counter and the
// additional data is the header plus the final flag, so chunks cannot be
// reordered, dropped or truncated undetected. keyCheck lets a wrong
// passphrase be told apart from a damaged file.
package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
)

// Errors returned when opening a backup.
var (
	ErrNotBackup       = errors.New("not a Crate backup file")
	ErrWrongPassphrase = errors.New("wrong passphrase")
	ErrCorrupt         = errors.New("backup is damaged or incomplete")
)

// Compression identifiers stored in the header.
const (
	CompZstd byte = 1
	CompGzip byte = 2
)

const (
	magic     = "CRBK"
	formatVer = 1
	headerLen = 52
	chunkSize = 64 << 10
	maxChunk  = chunkSize + 16
	kdfArgon  = 1
)

// KDF holds the Argon2id cost parameters stored in each backup.
type KDF struct {
	Time    uint32
	MemKiB  uint32
	Threads uint8
}

// DefaultKDF is used for new backups (64 MiB, 3 passes).
var DefaultKDF = KDF{Time: 3, MemKiB: 64 * 1024, Threads: 4}

// Limits applied to the parameters read from a file, so a crafted header
// cannot demand unbounded memory.
const (
	maxKDFTime    = 10
	maxKDFMemKiB  = 1 << 20 // 1 GiB
	maxKDFThreads = 16
)

// Header is the parsed container header.
type Header struct {
	Compression byte
	KDF         KDF
}

func deriveKey(pass string, salt []byte, k KDF) []byte {
	return argon2.IDKey([]byte(pass), salt, k.Time, k.MemKiB, k.Threads, 32)
}

func keyCheck(key, hdr []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("crate-backup-check"))
	m.Write(hdr[:headerLen-16])
	return m.Sum(nil)[:16]
}

type encWriter struct {
	w      io.Writer
	aead   cipher.AEAD
	hdr    []byte
	prefix [4]byte
	ctr    uint64
	buf    []byte
	err    error
	closed bool
}

// NewEncryptWriter writes the header to w and returns a writer that
// encrypts everything written to it. Close must be called to finish the
// stream; it does not close w.
func NewEncryptWriter(w io.Writer, passphrase string, comp byte, kdf KDF) (io.WriteCloser, error) {
	if passphrase == "" {
		return nil, errors.New("backup passphrase is empty")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	hdr := make([]byte, headerLen)
	copy(hdr, magic)
	hdr[4], hdr[5], hdr[6] = formatVer, comp, kdfArgon
	binary.BigEndian.PutUint32(hdr[7:], kdf.Time)
	binary.BigEndian.PutUint32(hdr[11:], kdf.MemKiB)
	hdr[15] = kdf.Threads
	copy(hdr[16:], salt)
	if _, err := rand.Read(hdr[32:36]); err != nil {
		return nil, err
	}
	key := deriveKey(passphrase, salt, kdf)
	copy(hdr[36:], keyCheck(key, hdr))

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(hdr); err != nil {
		return nil, err
	}
	e := &encWriter{w: w, aead: aead, hdr: hdr, buf: make([]byte, 0, chunkSize+1)}
	copy(e.prefix[:], hdr[32:36])
	return e, nil
}

func (e *encWriter) nonce() []byte {
	n := make([]byte, 12)
	copy(n, e.prefix[:])
	binary.BigEndian.PutUint64(n[4:], e.ctr)
	return n
}

func (e *encWriter) seal(plain []byte, final bool) error {
	flag := byte(0)
	if final {
		flag = 1
	}
	aad := append(append(make([]byte, 0, headerLen+1), e.hdr...), flag)
	ct := e.aead.Seal(nil, e.nonce(), plain, aad)
	e.ctr++
	var fh [5]byte
	fh[0] = flag
	binary.BigEndian.PutUint32(fh[1:], uint32(len(ct)))
	if _, err := e.w.Write(fh[:]); err != nil {
		return err
	}
	_, err := e.w.Write(ct)
	return err
}

func (e *encWriter) Write(p []byte) (int, error) {
	if e.err != nil {
		return 0, e.err
	}
	if e.closed {
		return 0, errors.New("backup: write after close")
	}
	n := len(p)
	for len(p) > 0 {
		// A chunk is only sealed as non-final once more data follows it.
		if len(e.buf) == chunkSize {
			if e.err = e.seal(e.buf, false); e.err != nil {
				return n - len(p), e.err
			}
			e.buf = e.buf[:0]
		}
		c := min(chunkSize-len(e.buf), len(p))
		e.buf = append(e.buf, p[:c]...)
		p = p[c:]
	}
	return n, nil
}

func (e *encWriter) Close() error {
	if e.closed {
		return e.err
	}
	e.closed = true
	if e.err == nil {
		e.err = e.seal(e.buf, true)
	}
	return e.err
}

type decReader struct {
	r     io.Reader
	aead  cipher.AEAD
	hdr   []byte
	pfx   [4]byte
	ctr   uint64
	plain []byte
	done  bool
	err   error
}

// NewDecryptReader reads and verifies the header, derives the key and
// returns a reader of the plaintext. Damage to the data surfaces as
// ErrCorrupt from Read (including truncation).
func NewDecryptReader(r io.Reader, passphrase string) (io.Reader, Header, error) {
	hdr := make([]byte, headerLen)
	if _, err := io.ReadFull(r, hdr); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, Header{}, ErrNotBackup
		}
		return nil, Header{}, err
	}
	if !bytes.Equal(hdr[:4], []byte(magic)) {
		return nil, Header{}, ErrNotBackup
	}
	if hdr[4] != formatVer {
		return nil, Header{}, fmt.Errorf("unsupported backup format version %d (this Crate reads version %d)", hdr[4], formatVer)
	}
	if hdr[5] != CompZstd && hdr[5] != CompGzip {
		return nil, Header{}, ErrNotBackup
	}
	if hdr[6] != kdfArgon {
		return nil, Header{}, ErrNotBackup
	}
	k := KDF{Time: binary.BigEndian.Uint32(hdr[7:]), MemKiB: binary.BigEndian.Uint32(hdr[11:]), Threads: hdr[15]}
	if k.Time < 1 || k.Time > maxKDFTime || k.MemKiB < 8 || k.MemKiB > maxKDFMemKiB || k.Threads < 1 || k.Threads > maxKDFThreads {
		return nil, Header{}, ErrNotBackup
	}
	key := deriveKey(passphrase, hdr[16:32], k)
	if !hmac.Equal(keyCheck(key, hdr), hdr[36:52]) {
		return nil, Header{}, ErrWrongPassphrase
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, Header{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, Header{}, err
	}
	d := &decReader{r: r, aead: aead, hdr: hdr}
	copy(d.pfx[:], hdr[32:36])
	return d, Header{Compression: hdr[5], KDF: k}, nil
}

func (d *decReader) Read(p []byte) (int, error) {
	for len(d.plain) == 0 {
		if d.err != nil {
			return 0, d.err
		}
		if d.done {
			return 0, io.EOF
		}
		d.err = d.next()
		if d.err != nil && d.err != io.EOF {
			return 0, d.err
		}
		if d.err == io.EOF && len(d.plain) == 0 {
			return 0, io.EOF
		}
	}
	n := copy(p, d.plain)
	d.plain = d.plain[n:]
	return n, nil
}

// next decrypts one chunk into d.plain. It returns io.EOF after the final chunk.
func (d *decReader) next() error {
	var fh [5]byte
	if _, err := io.ReadFull(d.r, fh[:]); err != nil {
		return ErrCorrupt // stream ended before the final chunk
	}
	flag := fh[0]
	n := binary.BigEndian.Uint32(fh[1:])
	if flag > 1 || n < 16 || n > maxChunk {
		return ErrCorrupt
	}
	ct := make([]byte, n)
	if _, err := io.ReadFull(d.r, ct); err != nil {
		return ErrCorrupt
	}
	nonce := make([]byte, 12)
	copy(nonce, d.pfx[:])
	binary.BigEndian.PutUint64(nonce[4:], d.ctr)
	d.ctr++
	aad := append(append(make([]byte, 0, headerLen+1), d.hdr...), flag)
	plain, err := d.aead.Open(nil, nonce, ct, aad)
	if err != nil {
		return ErrCorrupt
	}
	d.plain = plain
	if flag == 1 {
		d.done = true
		var one [1]byte
		if _, err := d.r.Read(one[:]); err != io.EOF {
			return fmt.Errorf("%w: data after the end of the backup", ErrCorrupt)
		}
		return io.EOF
	}
	return nil
}
