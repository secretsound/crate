package store

import (
	"context"
	"time"
)

// Passkey is a stored WebAuthn credential. Credential is the JSON encoding
// of the public credential data (no secrets).
type Passkey struct {
	ID         string     `json:"id"`
	UserID     string     `json:"-"`
	Name       string     `json:"name"`
	Credential string     `json:"-"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// ListPasskeys lists a user's passkeys.
func (s *Store) ListPasskeys(ctx context.Context, userID string) ([]Passkey, error) {
	rows, err := s.r.query(ctx, `SELECT id, user_id, name, credential, created_at, last_used_at FROM webauthn_credentials WHERE user_id = ? ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Passkey{}
	for rows.Next() {
		var p Passkey
		var ct, lu nullTime
		if err := rows.Scan(&p.ID, &p.UserID, &p.Name, &p.Credential, &ct, &lu); err != nil {
			return nil, err
		}
		p.CreatedAt, p.LastUsedAt = ct.Time, lu.ptr()
		out = append(out, p)
	}
	return out, rows.Err()
}

// SavePasskey stores a new credential.
func (s *Store) SavePasskey(ctx context.Context, p *Passkey) error {
	p.CreatedAt = now()
	_, err := s.r.exec(ctx, `INSERT INTO webauthn_credentials (id, user_id, name, credential, created_at) VALUES (?, ?, ?, ?, ?)`,
		p.ID, p.UserID, p.Name, p.Credential, s.ts(p.CreatedAt))
	return mapErr(err)
}

// UpdatePasskey stores the credential JSON again (sign counter) and marks it used.
func (s *Store) UpdatePasskey(ctx context.Context, id, credential string) error {
	_, err := s.r.exec(ctx, `UPDATE webauthn_credentials SET credential = ?, last_used_at = ? WHERE id = ?`, credential, s.ts(now()), id)
	return mapErr(err)
}

// DeletePasskey removes a user's passkey.
func (s *Store) DeletePasskey(ctx context.Context, userID, id string) error {
	res, err := s.r.exec(ctx, `DELETE FROM webauthn_credentials WHERE id = ? AND user_id = ?`, id, userID)
	return affected(res, err)
}

// SetSessionReauth marks a session as recently re-authenticated.
func (s *Store) SetSessionReauth(ctx context.Context, sessionHash string) error {
	_, err := s.r.exec(ctx, `UPDATE sessions SET reauth_at = ? WHERE id = ?`, s.ts(now()), sessionHash)
	return err
}
