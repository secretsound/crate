package store

import (
	"context"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

// Identity links a local user to an account at an OpenID Connect provider.
type Identity struct {
	ID     string `json:"id"`
	UserID string `json:"-"`
	Issuer string `json:"issuer"`
	// Subject is the provider's stable user id (the "sub" claim).
	Subject string `json:"-"`
	Email   string `json:"email"`
	// Provisioned marks accounts created by SSO; they have no usable password.
	Provisioned bool       `json:"provisioned"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
}

const identityCols = `id, user_id, issuer, subject, email, provisioned, created_at, last_login_at`

func scanIdentity(row interface{ Scan(...any) error }) (*Identity, error) {
	var (
		i      Identity
		ct, ll nullTime
	)
	if err := row.Scan(&i.ID, &i.UserID, &i.Issuer, &i.Subject, &i.Email, &i.Provisioned, &ct, &ll); err != nil {
		return nil, mapErr(err)
	}
	i.CreatedAt, i.LastLoginAt = ct.Time, ll.ptr()
	return &i, nil
}

// FindIdentity looks an identity up by provider and subject (ErrNotFound if unknown).
func (s *Store) FindIdentity(ctx context.Context, issuer, subject string) (*Identity, error) {
	return scanIdentity(s.r.queryRow(ctx, `SELECT `+identityCols+` FROM user_identities WHERE issuer = ? AND subject = ?`, issuer, subject))
}

// ListIdentities lists a user's linked identities.
func (s *Store) ListIdentities(ctx context.Context, userID string) ([]Identity, error) {
	rows, err := s.r.query(ctx, `SELECT `+identityCols+` FROM user_identities WHERE user_id = ? ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Identity{}
	for rows.Next() {
		i, err := scanIdentity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, rows.Err()
}

// CreateIdentity links an identity to a user (ErrConflict if it is linked already).
func (s *Store) CreateIdentity(ctx context.Context, i *Identity) error {
	return createIdentity(ctx, s.r, i)
}

func createIdentity(ctx context.Context, r runner, i *Identity) error {
	if i.ID == "" {
		i.ID = NewID()
	}
	t := now()
	i.CreatedAt, i.LastLoginAt = t, &t
	_, err := r.exec(ctx, `INSERT INTO user_identities (id, user_id, issuer, subject, email, provisioned, created_at, last_login_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, i.ID, i.UserID, i.Issuer, i.Subject, truncate(i.Email, 254), i.Provisioned, tsFor(r.d, t), tsFor(r.d, t))
	return mapErr(err)
}

// TouchIdentity records a successful login and the provider's current email.
func (s *Store) TouchIdentity(ctx context.Context, id, email string) error {
	_, err := s.r.exec(ctx, `UPDATE user_identities SET last_login_at = ?, email = ? WHERE id = ?`, s.ts(now()), truncate(email, 254), id)
	return mapErr(err)
}

// DeleteIdentity unlinks an identity from its owner.
func (s *Store) DeleteIdentity(ctx context.Context, userID, id string) error {
	res, err := s.r.exec(ctx, `DELETE FROM user_identities WHERE id = ? AND user_id = ?`, id, userID)
	return affected(res, err)
}

// ClearProvisioned marks a user's identities as no longer password-less
// (after the user or an admin set a real password).
func (s *Store) ClearProvisioned(ctx context.Context, userID string) error {
	_, err := s.r.exec(ctx, `UPDATE user_identities SET provisioned = ? WHERE user_id = ?`, false, userID)
	return mapErr(err)
}

// UsersByEmail returns the users whose email matches case-insensitively.
func (s *Store) UsersByEmail(ctx context.Context, email string) ([]User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil, nil
	}
	rows, err := s.r.query(ctx, `SELECT `+userCols+` FROM users WHERE lower(email) = ? ORDER BY created_at`, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// ProvisionIdentityUser creates a user together with its linked identity
// and, for a non-guest, membership in an optional custom space, atomically.
func (s *Store) ProvisionIdentityUser(ctx context.Context, u *User, i *Identity, spaceID string, spaceRole access.SpaceRole) error {
	return s.tx(ctx, func(r runner) error {
		if err := createUser(ctx, r, u); err != nil {
			return err
		}
		i.UserID, i.Provisioned = u.ID, true
		if err := createIdentity(ctx, r, i); err != nil {
			return err
		}
		if spaceID == "" {
			return nil
		}
		var kind string
		if err := r.queryRow(ctx, `SELECT kind FROM spaces WHERE id = ?`, spaceID).Scan(&kind); err != nil {
			return nil // the configured space was deleted: skip silently
		}
		if kind != string(access.KindCustom) {
			return nil
		}
		_, err := r.exec(ctx, `INSERT INTO space_members (space_id, user_id, role, created_at) VALUES (?, ?, ?, ?)`,
			spaceID, u.ID, string(spaceRole), tsFor(r.d, now()))
		return mapErr(err)
	})
}

// CreateSessionMethod is CreateSession for a session created by method
// ("password", "passkey", "sso", "guest").
func (s *Store) CreateSessionMethod(ctx context.Context, idHash, userID string, ttl time.Duration, userAgent, ip, method string) error {
	t := now()
	_, err := s.r.exec(ctx, `INSERT INTO sessions (id, user_id, created_at, expires_at, last_seen_at, user_agent, ip, method)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, idHash, userID, s.ts(t), s.ts(t.Add(ttl)), s.ts(t), truncate(userAgent, 512), ip, method)
	return mapErr(err)
}
