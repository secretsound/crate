package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

const userCols = `id, username, display_name, email, role, password_hash, disabled, created_at, family_role, active_space_id, ai_include_sensitive`

// userColsU is userCols for queries that alias users as u.
const userColsU = `u.id, u.username, u.display_name, u.email, u.role, u.password_hash, u.disabled, u.created_at, u.family_role, u.active_space_id, u.ai_include_sensitive`

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var (
		u  User
		ct nullTime
		fr string
	)
	if err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.PasswordHash, &u.Disabled, &ct, &fr, &u.ActiveSpaceID, &u.AIIncludeSensitive); err != nil {
		return nil, mapErr(err)
	}
	u.CreatedAt = ct.Time
	u.setFamilyRole(fr)
	return &u, nil
}

// CountUsers returns the number of user accounts.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser inserts u, filling ID and CreatedAt.
func (s *Store) CreateUser(ctx context.Context, u *User) error {
	return createUser(ctx, s.r, u)
}

// CreateFirstAdmin creates u as an admin only if no users exist yet.
// It returns ErrConflict if setup has already happened.
func (s *Store) CreateFirstAdmin(ctx context.Context, u *User) error {
	return s.tx(ctx, func(r runner) error {
		var n int
		if err := r.queryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrConflict
		}
		u.Role = RoleAdmin
		u.FamilyRole = access.RoleOwner
		return createUser(ctx, r, u)
	})
}

func createUser(ctx context.Context, r runner, u *User) error {
	if u.ID == "" {
		u.ID = NewID()
	}
	t := now()
	u.CreatedAt = t
	switch {
	case u.FamilyRole != "":
		u.Role = Role(u.FamilyRole.Legacy())
	case u.Role == RoleAdmin:
		u.FamilyRole = access.RoleOwner
	default:
		u.Role = RoleMember
		u.FamilyRole = access.RoleAdult
	}
	if _, err := r.exec(ctx, `INSERT INTO users (id, username, display_name, email, role, family_role, password_hash, disabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.DisplayName, u.Email, string(u.Role), string(u.FamilyRole), u.PasswordHash, u.Disabled, tsFor(r.d, t), tsFor(r.d, t)); err != nil {
		return mapErr(err)
	}
	if u.FamilyRole == access.RoleGuest {
		return nil // guests only see what they were given; they have no Personal space
	}
	return ensurePersonalSpace(ctx, r, u.ID)
}

func (u *User) setFamilyRole(fr string) {
	if role, ok := access.ParseRole(fr); ok {
		u.FamilyRole = role
	} else if u.Role == RoleAdmin {
		u.FamilyRole = access.RoleOwner
	} else {
		u.FamilyRole = access.RoleAdult
	}
}

func (s *Store) GetUser(ctx context.Context, id string) (*User, error) {
	return scanUser(s.r.queryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	return scanUser(s.r.queryRow(ctx, `SELECT `+userCols+` FROM users WHERE lower(username) = ?`, strings.ToLower(username)))
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.r.query(ctx, `SELECT `+userCols+` FROM users ORDER BY created_at`)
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

func (s *Store) UpdateUserPassword(ctx context.Context, id, hash string) error {
	_, err := s.r.exec(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, s.ts(now()), id)
	return err
}

// UserPatch holds the editable user attributes; nil fields are left unchanged.
type UserPatch struct {
	DisplayName *string
	Email       *string
	Username    *string
	Role        *Role
	// FamilyRole sets owner, adult, teen or guest and keeps Role in sync.
	FamilyRole *access.Role
	Disabled   *bool
	// AIIncludeSensitive is the personal bulk opt-in for sensitive documents.
	AIIncludeSensitive *bool
}

// UpdateUser applies p to user id. It returns ErrConflict when the change
// would leave no enabled admin.
func (s *Store) UpdateUser(ctx context.Context, id string, p UserPatch) (*User, error) {
	var out *User
	err := s.tx(ctx, func(r runner) error {
		u, err := scanUser(r.queryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
		if err != nil {
			return err
		}
		wasAdmin := u.Role == RoleAdmin && !u.Disabled
		if p.DisplayName != nil {
			u.DisplayName = *p.DisplayName
		}
		if p.Username != nil {
			next := strings.TrimSpace(*p.Username)
			if !strings.EqualFold(next, u.Username) {
				other, err := scanUser(r.queryRow(ctx, `SELECT `+userCols+` FROM users WHERE lower(username) = ?`, strings.ToLower(next)))
				if err == nil && other.ID != id {
					return fmt.Errorf("%w: username", ErrConflict)
				}
				if err != nil && !errors.Is(err, ErrNotFound) {
					return err
				}
			}
			u.Username = next
		}
		if p.Email != nil {
			email := strings.TrimSpace(*p.Email)
			if email != "" && !strings.EqualFold(email, u.Email) {
				var n int
				if err := r.queryRow(ctx, `SELECT COUNT(*) FROM users WHERE lower(email) = ? AND id <> ?`, strings.ToLower(email), id).Scan(&n); err != nil {
					return err
				}
				if n > 0 {
					return fmt.Errorf("%w: email", ErrConflict)
				}
			}
			u.Email = email
		}
		switch {
		case p.FamilyRole != nil:
			u.FamilyRole = *p.FamilyRole
			u.Role = Role(u.FamilyRole.Legacy())
		case p.Role != nil:
			u.Role = *p.Role
			if u.Role == RoleAdmin {
				u.FamilyRole = access.RoleOwner
			} else if u.FamilyRole == access.RoleOwner {
				u.FamilyRole = access.RoleAdult
			}
		}
		if p.Disabled != nil {
			u.Disabled = *p.Disabled
		}
		if p.AIIncludeSensitive != nil {
			u.AIIncludeSensitive = *p.AIIncludeSensitive
		}
		if wasAdmin && (u.Role != RoleAdmin || u.Disabled) {
			var n int
			if err := r.queryRow(ctx, `SELECT COUNT(*) FROM users WHERE role = ? AND disabled = ? AND id <> ?`,
				string(RoleAdmin), false, id).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("%w: last admin", ErrConflict)
			}
		}
		if _, err := r.exec(ctx, `UPDATE users SET username = ?, display_name = ?, email = ?, role = ?, family_role = ?, disabled = ?, ai_include_sensitive = ?, updated_at = ? WHERE id = ?`,
			u.Username, u.DisplayName, u.Email, string(u.Role), string(u.FamilyRole), u.Disabled, u.AIIncludeSensitive, tsFor(r.d, now()), id); err != nil {
			return mapErr(err)
		}
		out = u
		return nil
	})
	return out, err
}

// DeleteUserSessions signs a user out everywhere.
func (s *Store) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := s.r.exec(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}

// --- sessions ---

func (s *Store) CreateSession(ctx context.Context, idHash, userID string, ttl time.Duration, userAgent, ip string) error {
	return s.CreateSessionMethod(ctx, idHash, userID, ttl, userAgent, ip, "password")
}

// SessionUser resolves a non-expired session to its user.
func (s *Store) SessionUser(ctx context.Context, idHash string) (*User, *Session, error) {
	row := s.r.queryRow(ctx, `SELECT `+userColsU+`,
			s.created_at, s.expires_at, s.last_seen_at, s.reauth_at, s.method
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.expires_at > ?`, idHash, s.ts(now()))
	var (
		u              User
		uct            nullTime
		sct, sexp, sls nullTime
		sra            nullTime
		fr, method     string
	)
	if err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.PasswordHash, &u.Disabled, &uct, &fr, &u.ActiveSpaceID, &u.AIIncludeSensitive,
		&sct, &sexp, &sls, &sra, &method); err != nil {
		return nil, nil, mapErr(err)
	}
	u.CreatedAt = uct.Time
	u.setFamilyRole(fr)
	return &u, &Session{ID: idHash, UserID: u.ID, CreatedAt: sct.Time, ExpiresAt: sexp.Time, LastSeenAt: sls.Time, ReauthAt: sra.ptr(), Method: method}, nil
}

// TouchSession extends a session's expiry (sliding expiration).
func (s *Store) TouchSession(ctx context.Context, idHash string, ttl time.Duration) error {
	t := now()
	_, err := s.r.exec(ctx, `UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE id = ?`, s.ts(t), s.ts(t.Add(ttl)), idHash)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, idHash string) error {
	_, err := s.r.exec(ctx, `DELETE FROM sessions WHERE id = ?`, idHash)
	return err
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	res, err := s.r.exec(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, s.ts(now()))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- API tokens ---

func (s *Store) CreateAPIToken(ctx context.Context, t *APIToken, hash string) error {
	if t.ID == "" {
		t.ID = NewID()
	}
	t.CreatedAt = now()
	if t.Scope != "write" {
		t.Scope = "read"
	}
	_, err := s.r.exec(ctx, `INSERT INTO api_tokens (id, user_id, name, token_hash, prefix, created_at, expires_at, scope)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, t.ID, t.UserID, t.Name, hash, t.Prefix, s.ts(t.CreatedAt), tsPtr(s.Dialect, t.ExpiresAt), t.Scope)
	return mapErr(err)
}

// TokenUser resolves a valid API token hash to its user and records usage.
func (s *Store) TokenUser(ctx context.Context, hash string) (*User, error) {
	u, _, err := s.AuthenticateToken(ctx, hash)
	return u, err
}

// AuthenticateToken resolves a token hash to its user and scope (read or write).
func (s *Store) AuthenticateToken(ctx context.Context, hash string) (*User, string, error) {
	t := now()
	row := s.r.queryRow(ctx, `SELECT `+userColsU+`, t.id, t.scope
		FROM api_tokens t JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = ? AND (t.expires_at IS NULL OR t.expires_at > ?)`, hash, s.ts(t))
	var (
		u       User
		ct      nullTime
		tokenID string
		scope   string
		fr      string
	)
	if err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.PasswordHash, &u.Disabled, &ct, &fr, &u.ActiveSpaceID, &u.AIIncludeSensitive, &tokenID, &scope); err != nil {
		return nil, "", mapErr(err)
	}
	u.CreatedAt = ct.Time
	u.setFamilyRole(fr)
	if scope == "" {
		scope = "read"
	}
	_, _ = s.r.exec(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, s.ts(t), tokenID)
	return &u, scope, nil
}

func (s *Store) ListAPITokens(ctx context.Context, userID string) ([]APIToken, error) {
	rows, err := s.r.query(ctx, `SELECT id, user_id, name, prefix, created_at, last_used_at, expires_at, scope
		FROM api_tokens WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		var (
			t            APIToken
			ct, lu, exps nullTime
		)
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.Prefix, &ct, &lu, &exps, &t.Scope); err != nil {
			return nil, err
		}
		if t.Scope == "" {
			t.Scope = "read"
		}
		t.CreatedAt, t.LastUsedAt, t.ExpiresAt = ct.Time, lu.ptr(), exps.ptr()
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteAPIToken(ctx context.Context, userID, id string) error {
	res, err := s.r.exec(ctx, `DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, userID)
	return affected(res, err)
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return mapErr(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
