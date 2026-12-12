package notify

// Sealer encrypts destination secrets and key material at rest. The server
// uses secrets.Box (AES-256-GCM under the key in $DATA/secret.key).
type Sealer interface {
	Seal(plain []byte) (string, error)
	Open(sealed string) ([]byte, error)
}
