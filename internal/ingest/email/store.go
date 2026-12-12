package email

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

// Connection security.
const (
	SecurityTLS      = "tls"
	SecurityStartTLS = "starttls"
	SecurityNone     = "none"
)

// Auth types.
const (
	AuthPassword = "password"
	AuthOAuth2   = "oauth2" // a bearer access token via XOAUTH2
)

// AccountConfig is the non-secret account configuration.
type AccountConfig struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Security    string `json:"security"`
	Username    string `json:"username"`
	AuthType    string `json:"authType"`
	PollMinutes int    `json:"pollMinutes"`
	Preset      string `json:"preset"`
}

// Account is an IMAP account. Credentials are never serialized.
type Account struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Enabled     bool      `json:"enabled"`
	HasPassword bool      `json:"hasPassword"`
	Rules       []*Rule   `json:"rules"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	OwnerID     *string   `json:"-"`
	AccountConfig

	secret string
}

// Credentials are stored encrypted.
type Credentials struct {
	Password    string `json:"password,omitempty"`
	AccessToken string `json:"accessToken,omitempty"`
}

// Normalize fills defaults and validates.
func (c *AccountConfig) Normalize() error {
	c.Host = strings.TrimSpace(c.Host)
	c.Username = strings.TrimSpace(c.Username)
	if c.Host == "" || c.Username == "" {
		return fmt.Errorf("host and username are required")
	}
	switch c.Security {
	case "":
		c.Security = SecurityTLS
	case SecurityTLS, SecurityStartTLS, SecurityNone:
	default:
		return fmt.Errorf("security must be tls, starttls or none")
	}
	if c.Port == 0 {
		c.Port = 993
		if c.Security != SecurityTLS {
			c.Port = 143
		}
	}
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	switch c.AuthType {
	case "":
		c.AuthType = AuthPassword
	case AuthPassword, AuthOAuth2:
	default:
		return fmt.Errorf("authType must be password or oauth2")
	}
	if c.PollMinutes == 0 {
		c.PollMinutes = 10
	}
	if c.PollMinutes < 1 || c.PollMinutes > 7*24*60 {
		return fmt.Errorf("pollMinutes must be between 1 and 10080")
	}
	return nil
}

// Repo persists accounts, rules and processed message UIDs.
type Repo struct {
	st  *store.Store
	box *secrets.Box
}

func NewRepo(st *store.Store, box *secrets.Box) *Repo { return &Repo{st: st, box: box} }

func (r *Repo) scanAccount(row interface{ Scan(...any) error }) (*Account, error) {
	var (
		a      Account
		cfg    string
		ct, ut store.NullTime
	)
	if err := row.Scan(&a.ID, &a.Name, &a.Enabled, &cfg, &a.secret, &a.OwnerID, &ct, &ut); err != nil {
		return nil, store.MapErr(err)
	}
	_ = json.Unmarshal([]byte(cfg), &a.AccountConfig)
	a.CreatedAt, a.UpdatedAt = ct.Time, ut.Time
	a.HasPassword = a.secret != ""
	a.Rules = []*Rule{}
	return &a, nil
}

const accountCols = `id, name, enabled, config, secret, owner_id, created_at, updated_at`

// ListAccounts returns all accounts with their rules.
func (r *Repo) ListAccounts(ctx context.Context) ([]*Account, error) {
	rows, err := r.st.Query(ctx, `SELECT `+accountCols+` FROM email_accounts ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	var out []*Account
	byID := map[string]*Account{}
	for rows.Next() {
		a, err := r.scanAccount(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, a)
		byID[a.ID] = a
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rules, err := r.listRules(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, ru := range rules {
		if a := byID[ru.AccountID]; a != nil {
			a.Rules = append(a.Rules, ru)
		}
	}
	if out == nil {
		out = []*Account{}
	}
	return out, nil
}

// GetAccount returns one account with rules.
func (r *Repo) GetAccount(ctx context.Context, id string) (*Account, error) {
	a, err := r.scanAccount(r.st.QueryRow(ctx, `SELECT `+accountCols+` FROM email_accounts WHERE id = ?`, id))
	if err != nil {
		return nil, err
	}
	if a.Rules, err = r.listRules(ctx, id); err != nil {
		return nil, err
	}
	return a, nil
}

// Credentials decrypts the account's credentials.
func (r *Repo) Credentials(a *Account) (Credentials, error) {
	var c Credentials
	err := r.box.OpenJSON(a.secret, &c)
	return c, err
}

// SaveAccount inserts or updates a. When creds is nil the stored
// credentials are kept.
func (r *Repo) SaveAccount(ctx context.Context, a *Account, creds *Credentials) error {
	cfg, err := json.Marshal(a.AccountConfig)
	if err != nil {
		return err
	}
	if creds != nil {
		if a.secret, err = r.box.SealJSON(creds); err != nil {
			return err
		}
		if creds.Password == "" && creds.AccessToken == "" {
			a.secret = ""
		}
	}
	a.HasPassword = a.secret != ""
	t := time.Now().UTC()
	a.UpdatedAt = t
	if a.ID == "" {
		a.ID = store.NewID()
		a.CreatedAt = t
		_, err = r.st.Exec(ctx, `INSERT INTO email_accounts (id, name, enabled, config, secret, owner_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			a.ID, a.Name, a.Enabled, string(cfg), a.secret, a.OwnerID, r.st.TS(t), r.st.TS(t))
		return err
	}
	return store.Affected(r.st.Exec(ctx, `UPDATE email_accounts SET name = ?, enabled = ?, config = ?, secret = ?, updated_at = ? WHERE id = ?`,
		a.Name, a.Enabled, string(cfg), a.secret, r.st.TS(t), a.ID))
}

// DeleteAccount removes an account, its rules and UID history.
func (r *Repo) DeleteAccount(ctx context.Context, id string) error {
	return store.Affected(r.st.Exec(ctx, `DELETE FROM email_accounts WHERE id = ?`, id))
}

func (r *Repo) listRules(ctx context.Context, accountID string) ([]*Rule, error) {
	q := `SELECT id, account_id, position, enabled, config, created_at FROM email_rules`
	var args []any
	if accountID != "" {
		q += ` WHERE account_id = ?`
		args = append(args, accountID)
	}
	rows, err := r.st.Query(ctx, q+` ORDER BY position, created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Rule{}
	for rows.Next() {
		var (
			ru  Rule
			cfg string
			ct  store.NullTime
		)
		if err := rows.Scan(&ru.ID, &ru.AccountID, &ru.Position, &ru.Enabled, &cfg, &ct); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(cfg), &ru.RuleConfig)
		_ = ru.RuleConfig.Normalize()
		ru.CreatedAt = ct.Time
		out = append(out, &ru)
	}
	return out, rows.Err()
}

// ReplaceRules stores the account's rule list in order, keeping IDs of
// rules that are passed back.
func (r *Repo) ReplaceRules(ctx context.Context, accountID string, rules []*Rule) error {
	existing, err := r.listRules(ctx, accountID)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, ru := range rules {
		if ru.ID != "" {
			keep[ru.ID] = true
		}
	}
	for _, ru := range existing {
		if !keep[ru.ID] {
			if _, err := r.st.Exec(ctx, `DELETE FROM email_rules WHERE id = ?`, ru.ID); err != nil {
				return err
			}
		}
	}
	known := map[string]bool{}
	for _, ru := range existing {
		known[ru.ID] = true
	}
	t := time.Now().UTC()
	for i, ru := range rules {
		ru.AccountID, ru.Position = accountID, i
		cfg, err := json.Marshal(ru.RuleConfig)
		if err != nil {
			return err
		}
		if ru.ID != "" && known[ru.ID] {
			if _, err := r.st.Exec(ctx, `UPDATE email_rules SET position = ?, enabled = ?, config = ?, updated_at = ? WHERE id = ?`,
				i, ru.Enabled, string(cfg), r.st.TS(t), ru.ID); err != nil {
				return err
			}
			continue
		}
		ru.ID, ru.CreatedAt = store.NewID(), t
		if _, err := r.st.Exec(ctx, `INSERT INTO email_rules (id, account_id, position, enabled, config, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			ru.ID, accountID, i, ru.Enabled, string(cfg), r.st.TS(t), r.st.TS(t)); err != nil {
			return err
		}
	}
	return nil
}

// ProcessedUIDs returns the UIDs already handled in a mailbox for the given
// UIDVALIDITY.
func (r *Repo) ProcessedUIDs(ctx context.Context, accountID, mailbox string, uidValidity uint32) (map[uint32]bool, error) {
	rows, err := r.st.Query(ctx, `SELECT uid FROM email_processed WHERE account_id = ? AND mailbox = ? AND uid_validity = ?`,
		accountID, mailbox, int64(uidValidity))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uint32]bool{}
	for rows.Next() {
		var uid int64
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		out[uint32(uid)] = true
	}
	return out, rows.Err()
}

// MarkProcessed records a handled message.
func (r *Repo) MarkProcessed(ctx context.Context, accountID, mailbox string, uidValidity, uid uint32) error {
	_, err := r.st.Exec(ctx, `INSERT INTO email_processed (account_id, mailbox, uid_validity, uid, processed_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING`, accountID, mailbox, int64(uidValidity), int64(uid), r.st.TS(time.Now()))
	return err
}

// ForgetProcessed clears UID history so messages are evaluated again.
func (r *Repo) ForgetProcessed(ctx context.Context, accountID string) error {
	_, err := r.st.Exec(ctx, `DELETE FROM email_processed WHERE account_id = ?`, accountID)
	return err
}
