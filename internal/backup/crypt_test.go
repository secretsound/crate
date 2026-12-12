package backup

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"testing"
)

// fastKDF keeps tests quick; production uses DefaultKDF.
var fastKDF = KDF{Time: 1, MemKiB: 8, Threads: 1}

func encrypt(t *testing.T, plain []byte, pass string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w, err := NewEncryptWriter(&buf, pass, CompZstd, fastKDF)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRoundTripSizes(t *testing.T) {
	// Boundaries around the chunk size, including empty and exact multiples.
	for _, n := range []int{0, 1, chunkSize - 1, chunkSize, chunkSize + 1, 3 * chunkSize, 3*chunkSize + 7} {
		plain := make([]byte, n)
		_, _ = rand.Read(plain)
		enc := encrypt(t, plain, "correct horse battery staple")
		r, hdr, err := NewDecryptReader(bytes.NewReader(enc), "correct horse battery staple")
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if hdr.Compression != CompZstd || hdr.KDF != fastKDF {
			t.Errorf("header: %+v", hdr)
		}
		got, err := io.ReadAll(r)
		if err != nil {
			t.Fatalf("n=%d read: %v", n, err)
		}
		if !bytes.Equal(got, plain) {
			t.Fatalf("n=%d: plaintext mismatch", n)
		}
	}
}

func TestCiphertextHidesPlaintext(t *testing.T) {
	plain := bytes.Repeat([]byte("SECRET-DOCUMENT-CONTENT "), 1000)
	enc := encrypt(t, plain, "pw-12345678")
	if bytes.Contains(enc, []byte("SECRET-DOCUMENT")) {
		t.Fatal("plaintext visible in the encrypted file")
	}
	// Two encryptions of the same data differ (random salt and nonce prefix).
	if bytes.Equal(enc, encrypt(t, plain, "pw-12345678")) {
		t.Fatal("encryption is deterministic")
	}
}

func TestWrongPassphrase(t *testing.T) {
	enc := encrypt(t, []byte("hello"), "right-passphrase")
	_, _, err := NewDecryptReader(bytes.NewReader(enc), "wrong-passphrase")
	if !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("got %v, want ErrWrongPassphrase", err)
	}
	if _, _, err := NewDecryptReader(bytes.NewReader(enc), ""); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("empty passphrase: %v", err)
	}
}

func TestNotABackup(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("short"), bytes.Repeat([]byte("x"), 200)} {
		if _, _, err := NewDecryptReader(bytes.NewReader(data), "pw"); !errors.Is(err, ErrNotBackup) {
			t.Errorf("%d bytes: %v", len(data), err)
		}
	}
}

func TestTamperingAndTruncationDetected(t *testing.T) {
	plain := make([]byte, 3*chunkSize+100)
	_, _ = rand.Read(plain)
	enc := encrypt(t, plain, "pw-12345678")

	readAll := func(b []byte) error {
		r, _, err := NewDecryptReader(bytes.NewReader(b), "pw-12345678")
		if err != nil {
			return err
		}
		_, err = io.ReadAll(r)
		return err
	}
	if err := readAll(enc); err != nil {
		t.Fatalf("intact: %v", err)
	}

	flipped := bytes.Clone(enc)
	flipped[len(flipped)/2] ^= 0x01
	if err := readAll(flipped); !errors.Is(err, ErrCorrupt) {
		t.Errorf("bit flip: %v", err)
	}
	for _, cut := range []int{1, 17, chunkSize, len(enc) - headerLen - 5} {
		if err := readAll(enc[:len(enc)-cut]); !errors.Is(err, ErrCorrupt) {
			t.Errorf("truncated by %d: %v", cut, err)
		}
	}
	if err := readAll(append(bytes.Clone(enc), 0)); !errors.Is(err, ErrCorrupt) {
		t.Errorf("trailing data: %v", err)
	}

	// Dropping a whole middle chunk must fail (counter-bound nonces).
	first := headerLen + 5 + chunkSize + 16
	dropped := append(bytes.Clone(enc[:first]), enc[first+5+chunkSize+16:]...)
	if err := readAll(dropped); !errors.Is(err, ErrCorrupt) {
		t.Errorf("dropped chunk: %v", err)
	}
}

func TestHeaderTamperingRejected(t *testing.T) {
	enc := encrypt(t, []byte("data"), "pw-12345678")
	bad := bytes.Clone(enc)
	bad[5] = CompGzip // change the compression flag
	if _, _, err := NewDecryptReader(bytes.NewReader(bad), "pw-12345678"); !errors.Is(err, ErrWrongPassphrase) {
		t.Errorf("header change must fail the key check, got %v", err)
	}
	// Absurd KDF cost in a crafted header is refused before deriving a key.
	huge := bytes.Clone(enc)
	huge[11], huge[12], huge[13], huge[14] = 0xff, 0xff, 0xff, 0xff
	if _, _, err := NewDecryptReader(bytes.NewReader(huge), "pw-12345678"); !errors.Is(err, ErrNotBackup) {
		t.Errorf("huge memory cost: %v", err)
	}
}
