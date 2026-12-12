package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const userCols = `id, username, display_name, email, role, password_hash, disabled, created_at`

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var (
		u  User
		ct nullTime
	)
	if err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.PasswordHash, &u.Disabled, &ct); err != nil {
		return nil, mapErr(err)
	}
	u.CreatedAt = ct.Time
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
		return createUser(ctx, r, u)
	})
}

func createUser(ctx context.Context, r runner, u *User) error {
	if u.ID == "" {
		u.ID = NewID()
	}
	t := now()
	u.CreatedAt = t
	if u.Role == "" {
		u.Role = RoleMember
	}
	_, err := r.exec(ctx, `INSERT INTO users (id, username, display_name, email, role, password_hash, disabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.DisplayName, u.Email, string(u.Role), u.PasswordHash, u.Disabled, tsFor(r.d, t), tsFor(r.d, t))
	return mapErr(err)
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

// UserPatch holds the admin-editable user attributes; nil fields are left unchanged.
type UserPatch struct {
	DisplayName *string
	Email       *string
	Role        *Role
	Disabled    *bool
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
		if p.Email != nil {
			u.Email = *p.Email
		}
		if p.Role != nil {
			u.Role = *p.Role
		}
		if p.Disabled != nil {
			u.Disabled = *p.Disabled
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
		if _, err := r.exec(ctx, `UPDATE users SET display_name = ?, email = ?, role = ?, disabled = ?, updated_at = ? WHERE id = ?`,
			u.DisplayName, u.Email, string(u.Role), u.Disabled, tsFor(r.d, now()), id); err != nil {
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
	t := now()
	_, err := s.r.exec(ctx, `INSERT INTO sessions (id, user_id, created_at, expires_at, last_seen_at, user_agent, ip)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, idHash, userID, s.ts(t), s.ts(t.Add(ttl)), s.ts(t), truncate(userAgent, 512), ip)
	return mapErr(err)
}

// SessionUser resolves a non-expired session to its user.
func (s *Store) SessionUser(ctx context.Context, idHash string) (*User, *Session, error) {
	row := s.r.queryRow(ctx, `SELECT u.id, u.username, u.display_name, u.email, u.role, u.password_hash, u.disabled, u.created_at,
			s.created_at, s.expires_at, s.last_seen_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.expires_at > ?`, idHash, s.ts(now()))
	var (
		u              User
		uct            nullTime
		sct, sexp, sls nullTime
	)
	if err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.PasswordHash, &u.Disabled, &uct, &sct, &sexp, &sls); err != nil {
		return nil, nil, mapErr(err)
	}
	u.CreatedAt = uct.Time
	return &u, &Session{ID: idHash, UserID: u.ID, CreatedAt: sct.Time, ExpiresAt: sexp.Time, LastSeenAt: sls.Time}, nil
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
	row := s.r.queryRow(ctx, `SELECT u.id, u.username, u.display_name, u.email, u.role, u.password_hash, u.disabled, u.created_at, t.id, t.scope
		FROM api_tokens t JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = ? AND (t.expires_at IS NULL OR t.expires_at > ?)`, hash, s.ts(t))
	var (
		u       User
		ct      nullTime
		tokenID string
		scope   string
	)
	if err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.PasswordHash, &u.Disabled, &ct, &tokenID, &scope); err != nil {
		return nil, "", mapErr(err)
	}
	u.CreatedAt = ct.Time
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
