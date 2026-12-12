// Package telegram lets people send photos and documents to Crate from a
// Telegram bot. It polls the Bot API (getUpdates), so Crate needs no inbound
// port or public address.
package telegram

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

const configID = "default"

// Config is the bot configuration without the token.
type Config struct {
	Enabled     bool      `json:"enabled"`
	HasToken    bool      `json:"hasToken"`
	BotUsername string    `json:"botUsername"`
	LastError   string    `json:"lastError"`
	Offset      int64     `json:"-"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Allowed maps a Telegram user or group chat ID to a Crate user.
type Allowed struct {
	ID         string    `json:"id"`
	TelegramID int64     `json:"telegramId"`
	Label      string    `json:"label"`
	UserID     string    `json:"userId"`
	Username   string    `json:"username"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Repo persists the bot configuration, allowed IDs and pending replies.
type Repo struct {
	st  *store.Store
	box *secrets.Box
}

func NewRepo(st *store.Store, box *secrets.Box) *Repo { return &Repo{st: st, box: box} }

// Config returns the configuration, or defaults when none is saved.
func (r *Repo) Config(ctx context.Context) (*Config, error) {
	cfg, _, err := r.load(ctx)
	return cfg, err
}

func (r *Repo) load(ctx context.Context) (*Config, string, error) {
	var (
		c       Config
		sealed  string
		updated store.NullTime
	)
	err := r.st.QueryRow(ctx, `SELECT enabled, token_sealed, bot_username, update_offset, last_error, updated_at FROM telegram_config WHERE id = ?`, configID).
		Scan(&c.Enabled, &sealed, &c.BotUsername, &c.Offset, &c.LastError, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return &Config{}, "", nil
	}
	if err != nil {
		return nil, "", store.MapErr(err)
	}
	c.UpdatedAt = updated.Time
	c.HasToken = sealed != ""
	token := ""
	if sealed != "" {
		raw, err := r.box.Open(sealed)
		if err != nil {
			c.LastError = "the saved bot token cannot be decrypted; enter it again"
			c.HasToken = false
		} else {
			token = string(raw)
		}
	}
	return &c, token, nil
}

// Credentials returns the configuration and the plain token.
func (r *Repo) Credentials(ctx context.Context) (*Config, string, error) { return r.load(ctx) }

func (r *Repo) upsert(ctx context.Context, set string, args ...any) error {
	now := r.st.TS(time.Now())
	res, err := r.st.Exec(ctx, `UPDATE telegram_config SET `+set+`, updated_at = ? WHERE id = ?`, append(args, now, configID)...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	if _, err := r.st.Exec(ctx, `INSERT INTO telegram_config (id, enabled, token_sealed, bot_username, update_offset, last_error, updated_at)
		VALUES (?, ?, '', '', 0, '', ?)`, configID, false, now); err != nil {
		return err
	}
	_, err = r.st.Exec(ctx, `UPDATE telegram_config SET `+set+`, updated_at = ? WHERE id = ?`, append(args, now, configID)...)
	return err
}

// SetToken seals and stores a verified token and resets the update offset.
func (r *Repo) SetToken(ctx context.Context, token, botUsername string) error {
	sealed, err := r.box.Seal([]byte(token))
	if err != nil {
		return err
	}
	return r.upsert(ctx, `token_sealed = ?, bot_username = ?, update_offset = 0, last_error = ''`, sealed, botUsername)
}

// SetEnabled turns polling on or off.
func (r *Repo) SetEnabled(ctx context.Context, on bool) error {
	return r.upsert(ctx, `enabled = ?`, on)
}

// SetError records the last polling error ("" clears it).
func (r *Repo) SetError(ctx context.Context, msg string) error {
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return r.upsert(ctx, `last_error = ?`, msg)
}

// SetOffset stores the next getUpdates offset.
func (r *Repo) SetOffset(ctx context.Context, offset int64) error {
	return r.upsert(ctx, `update_offset = ?`, offset)
}

// ClearToken removes the token and disables the bot.
func (r *Repo) ClearToken(ctx context.Context) error {
	return r.upsert(ctx, `enabled = ?, token_sealed = '', bot_username = '', update_offset = 0, last_error = ''`, false)
}

const allowedCols = `a.id, a.telegram_id, a.label, a.user_id, u.username, a.created_at`

func scanAllowed(row interface{ Scan(...any) error }) (*Allowed, error) {
	var (
		a       Allowed
		created store.NullTime
	)
	if err := row.Scan(&a.ID, &a.TelegramID, &a.Label, &a.UserID, &a.Username, &created); err != nil {
		return nil, store.MapErr(err)
	}
	a.CreatedAt = created.Time
	return &a, nil
}

// ListAllowed returns the allowed IDs.
func (r *Repo) ListAllowed(ctx context.Context) ([]*Allowed, error) {
	rows, err := r.st.Query(ctx, `SELECT `+allowedCols+` FROM telegram_allowed a JOIN users u ON u.id = a.user_id ORDER BY a.created_at, a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Allowed{}
	for rows.Next() {
		a, err := scanAllowed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AllowedByTelegramID finds the entry for a Telegram user or chat ID.
func (r *Repo) AllowedByTelegramID(ctx context.Context, id int64) (*Allowed, error) {
	return scanAllowed(r.st.QueryRow(ctx, `SELECT `+allowedCols+` FROM telegram_allowed a JOIN users u ON u.id = a.user_id WHERE a.telegram_id = ?`, id))
}

// AddAllowed maps a Telegram ID to a Crate user.
func (r *Repo) AddAllowed(ctx context.Context, telegramID int64, label, userID string) (*Allowed, error) {
	if telegramID == 0 {
		return nil, fmt.Errorf("%w: enter the Telegram user or chat ID", store.ErrInvalidInput)
	}
	label = strings.TrimSpace(label)
	if len(label) > 80 {
		return nil, fmt.Errorf("%w: label is too long", store.ErrInvalidInput)
	}
	if _, err := r.st.GetUser(ctx, userID); err != nil {
		return nil, fmt.Errorf("%w: choose a Crate user", store.ErrInvalidInput)
	}
	id := store.NewID()
	if _, err := r.st.Exec(ctx, `INSERT INTO telegram_allowed (id, telegram_id, label, user_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		id, telegramID, label, userID, r.st.TS(time.Now())); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, fmt.Errorf("%w: that Telegram ID is already allowed", store.ErrConflict)
		}
		return nil, err
	}
	return scanAllowed(r.st.QueryRow(ctx, `SELECT `+allowedCols+` FROM telegram_allowed a JOIN users u ON u.id = a.user_id WHERE a.id = ?`, id))
}

// DeleteAllowed removes an allowed ID.
func (r *Repo) DeleteAllowed(ctx context.Context, id string) error {
	return store.Affected(r.st.Exec(ctx, `DELETE FROM telegram_allowed WHERE id = ?`, id))
}

// pending is a reply owed once a document has been processed.
type pending struct {
	DocumentID string
	ChatID     int64
	MessageID  int64
	Title      string
	Status     string
}

func (r *Repo) addPending(ctx context.Context, docID string, chatID, messageID int64) error {
	_, err := r.st.Exec(ctx, `INSERT INTO telegram_pending (document_id, chat_id, message_id, created_at) VALUES (?, ?, ?, ?)`,
		docID, chatID, messageID, r.st.TS(time.Now()))
	if errors.Is(err, store.ErrConflict) {
		return nil
	}
	return err
}

// finished returns pending replies whose document is ready or failed.
func (r *Repo) finished(ctx context.Context) ([]pending, error) {
	rows, err := r.st.Query(ctx, `SELECT p.document_id, p.chat_id, p.message_id, d.title, d.status
		FROM telegram_pending p JOIN documents d ON d.id = p.document_id
		WHERE d.status IN ('ready', 'failed') ORDER BY p.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.DocumentID, &p.ChatID, &p.MessageID, &p.Title, &p.Status); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repo) deletePending(ctx context.Context, docID string) error {
	_, err := r.st.Exec(ctx, `DELETE FROM telegram_pending WHERE document_id = ?`, docID)
	return err
}

// expirePending drops replies that were never answered (for example a
// document stuck in the queue for days).
func (r *Repo) expirePending(ctx context.Context, before time.Time) error {
	_, err := r.st.Exec(ctx, `DELETE FROM telegram_pending WHERE created_at < ?`, r.st.TS(before))
	return err
}
