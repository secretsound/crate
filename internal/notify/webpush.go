package notify

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// VAPIDKeys identify this server to push services (RFC 8292).
type VAPIDKeys struct {
	Private *ecdsa.PrivateKey
	// Public is the uncompressed P-256 point, base64url (what browsers
	// expect as applicationServerKey).
	Public string
}

// GenerateVAPID creates a new key pair.
func GenerateVAPID() (*VAPIDKeys, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return vapidFrom(k)
}

func vapidFrom(k *ecdsa.PrivateKey) (*VAPIDKeys, error) {
	pub, err := k.PublicKey.ECDH()
	if err != nil {
		return nil, err
	}
	return &VAPIDKeys{Private: k, Public: base64.RawURLEncoding.EncodeToString(pub.Bytes())}, nil
}

// MarshalVAPID encodes the private key as PKCS#8 DER.
func MarshalVAPID(k *VAPIDKeys) ([]byte, error) { return x509.MarshalPKCS8PrivateKey(k.Private) }

// ParseVAPID decodes a key from MarshalVAPID.
func ParseVAPID(der []byte) (*VAPIDKeys, error) {
	key, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	ek, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("VAPID key is not ECDSA")
	}
	return vapidFrom(ek)
}

// PushSubscription is a browser PushSubscription.
type PushSubscription struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

// PushPayload is what the service worker receives.
type PushPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url,omitempty"`
	Tag   string `json:"tag,omitempty"`
}

// ErrSubscriptionGone means the push service no longer knows the
// subscription; it should be deleted.
var ErrSubscriptionGone = errors.New("push subscription expired")

func decodeB64(s string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("invalid base64")
}

// EncryptPush encrypts plaintext for a subscription using aes128gcm
// (RFC 8291). salt and the application server key are random unless given
// (tests).
func EncryptPush(sub PushSubscription, plaintext []byte, asKey *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	uaPubBytes, err := decodeB64(sub.P256dh)
	if err != nil {
		return nil, fmt.Errorf("p256dh: %w", err)
	}
	authSecret, err := decodeB64(sub.Auth)
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPubBytes)
	if err != nil {
		return nil, fmt.Errorf("p256dh: %w", err)
	}
	if asKey == nil {
		if asKey, err = ecdh.P256().GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
	}
	if salt == nil {
		salt = make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
	}
	shared, err := asKey.ECDH(uaPub)
	if err != nil {
		return nil, err
	}
	asPub := asKey.PublicKey().Bytes()

	keyInfo := append(append([]byte("WebPush: info\x00"), uaPubBytes...), asPub...)
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	record := append(append([]byte{}, plaintext...), 0x02) // last-record delimiter
	ct := gcm.Seal(nil, nonce, record, nil)

	var out bytes.Buffer
	out.Write(salt)
	_ = binary.Write(&out, binary.BigEndian, uint32(4096))
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	out.Write(ct)
	return out.Bytes(), nil
}

// vapidJWT signs the VAPID claims for the push service's origin.
func vapidJWT(k *VAPIDKeys, endpoint, subject string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return "", errors.New("invalid push endpoint")
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": subject,
	})
	signing := header + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, k.Private, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// SendPush delivers an encrypted payload to one subscription.
func (s *Sender) SendPush(ctx context.Context, keys *VAPIDKeys, subject string, sub PushSubscription, p PushPayload) error {
	plain, err := json.Marshal(p)
	if err != nil {
		return err
	}
	body, err := EncryptPush(sub, plain, nil, nil)
	if err != nil {
		return err
	}
	jwt, err := vapidJWT(keys, sub.Endpoint, subject, time.Now())
	if err != nil {
		return err
	}
	headers := map[string]string{
		"Content-Type":     "application/octet-stream",
		"Content-Encoding": "aes128gcm",
		"TTL":              strconv.Itoa(24 * 3600),
		"Urgency":          "normal",
		"Authorization":    "vapid t=" + jwt + ", k=" + keys.Public,
	}
	err = s.do(ctx, http.MethodPost, sub.Endpoint, headers, body)
	var he *HTTPError
	if errors.As(err, &he) && (he.Status == http.StatusNotFound || he.Status == http.StatusGone) {
		return ErrSubscriptionGone
	}
	return err
}
