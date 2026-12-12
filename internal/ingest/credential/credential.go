// Package credential checks the shared scanner login (WebDAV and FTP) and
// API tokens. The password is stored as an argon2id hash in settings.
package credential

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/store"
)

const (
	KeyUser         = "scannerUsername"
	KeyPasswordHash = "scannerPasswordHash"
	KeyFTPEnabled   = "ftpEnabled"
	KeyFTPPort      = "ftpPort"
	KeyFTPPublic    = "ftpPublicHost"
	KeyBarcodes     = "barcodesEnabled"

	DefaultUser = "scanner"
	DefaultPort = 2121
)

// Scanner is the non-secret scanner login.
type Scanner struct {
	Username    string `json:"username"`
	HasPassword bool   `json:"hasPassword"`
}

// FTP is the optional FTP server configuration. The password is the scanner
// password; it is never returned.
type FTP struct {
	Enabled     bool   `json:"enabled"`
	Port        int    `json:"port"`
	PublicHost  string `json:"publicHost"`
	Username    string `json:"username"`
	HasPassword bool   `json:"hasPassword"`
}

func load(ctx context.Context, st *store.Store) (map[string]json.RawMessage, error) {
	if st == nil {
		return map[string]json.RawMessage{}, nil
	}
	return st.GetSettings(ctx)
}

func str(m map[string]json.RawMessage, key, def string) string {
	raw, ok := m[key]
	if !ok {
		return def
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return def
	}
	return s
}

func boolean(m map[string]json.RawMessage, key string, def bool) bool {
	raw, ok := m[key]
	if !ok {
		return def
	}
	var b bool
	if json.Unmarshal(raw, &b) != nil {
		return def
	}
	return b
}

func integer(m map[string]json.RawMessage, key string, def int) int {
	raw, ok := m[key]
	if !ok {
		return def
	}
	var n int
	if json.Unmarshal(raw, &n) != nil {
		return def
	}
	return n
}

// LoadScanner reads the scanner username and whether a password is set.
func LoadScanner(ctx context.Context, st *store.Store) (Scanner, error) {
	m, err := load(ctx, st)
	if err != nil {
		return Scanner{}, err
	}
	user := strings.TrimSpace(str(m, KeyUser, DefaultUser))
	if user == "" {
		user = DefaultUser
	}
	return Scanner{Username: user, HasPassword: str(m, KeyPasswordHash, "") != ""}, nil
}

// LoadFTP reads the FTP settings.
func LoadFTP(ctx context.Context, st *store.Store) (FTP, error) {
	m, err := load(ctx, st)
	if err != nil {
		return FTP{}, err
	}
	sc, err := LoadScanner(ctx, st)
	if err != nil {
		return FTP{}, err
	}
	port := integer(m, KeyFTPPort, DefaultPort)
	if port < 1 || port > 65535 {
		port = DefaultPort
	}
	return FTP{
		Enabled: boolean(m, KeyFTPEnabled, false), Port: port,
		PublicHost: strings.TrimSpace(str(m, KeyFTPPublic, "")),
		Username:   sc.Username, HasPassword: sc.HasPassword,
	}, nil
}

// SetScanner stores the username and, when password is non-nil, replaces the
// password. An empty password clears it. The password must be at least 8
// characters when set.
func SetScanner(ctx context.Context, st *store.Store, username string, password *string) (Scanner, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		username = DefaultUser
	}
	if len(username) > 64 {
		return Scanner{}, errInput("username is too long")
	}
	patch := map[string]json.RawMessage{KeyUser: mustJSON(username)}
	if password != nil {
		if *password == "" {
			patch[KeyPasswordHash] = []byte("null")
		} else {
			if err := auth.ValidatePassword(*password); err != nil {
				return Scanner{}, errInput(err.Error())
			}
			hash, err := auth.HashPassword(*password)
			if err != nil {
				return Scanner{}, err
			}
			patch[KeyPasswordHash] = mustJSON(hash)
		}
	}
	if err := st.PatchSettings(ctx, patch); err != nil {
		return Scanner{}, err
	}
	return LoadScanner(ctx, st)
}

// SetFTP stores the FTP toggle, port and advertised address.
func SetFTP(ctx context.Context, st *store.Store, enabled bool, port int, publicHost string) (FTP, error) {
	if port == 0 {
		port = DefaultPort
	}
	if port < 1 || port > 65535 {
		return FTP{}, errInput("port must be between 1 and 65535")
	}
	publicHost = strings.TrimSpace(publicHost)
	if publicHost != "" && strings.ContainsAny(publicHost, " /") {
		return FTP{}, errInput("public host must be an IP address or hostname without a scheme")
	}
	err := st.PatchSettings(ctx, map[string]json.RawMessage{
		KeyFTPEnabled: mustJSON(enabled),
		KeyFTPPort:    mustJSON(port),
		KeyFTPPublic:  mustJSON(publicHost),
	})
	if err != nil {
		return FTP{}, err
	}
	return LoadFTP(ctx, st)
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

type inputError string

func (e inputError) Error() string { return string(e) }

func errInput(msg string) error { return inputError(msg) }

// IsInput reports validation errors from SetScanner and SetFTP.
func IsInput(err error) bool {
	_, ok := err.(inputError)
	return ok
}

// UserFromToken resolves a Crate API token.
func UserFromToken(ctx context.Context, st *store.Store, token string) (*store.User, error) {
	token = strings.TrimSpace(token)
	if token == "" || st == nil {
		return nil, nil
	}
	u, err := st.TokenUser(ctx, auth.HashToken(token))
	if err != nil {
		return nil, err
	}
	return u, nil
}

// UserFromScanner checks the scanner username and password and returns the
// oldest admin, who owns documents that arrive this way.
func UserFromScanner(ctx context.Context, st *store.Store, username, password string) (*store.User, error) {
	m, err := load(ctx, st)
	if err != nil {
		return nil, err
	}
	hash := str(m, KeyPasswordHash, "")
	if hash == "" {
		return nil, nil
	}
	want := strings.TrimSpace(str(m, KeyUser, DefaultUser))
	if !strings.EqualFold(strings.TrimSpace(username), want) {
		return nil, nil
	}
	ok, err := auth.VerifyPassword(password, hash)
	if err != nil || !ok {
		return nil, nil
	}
	return FirstAdmin(ctx, st)
}

// FirstAdmin returns the oldest admin account.
func FirstAdmin(ctx context.Context, st *store.Store) (*store.User, error) {
	users, err := st.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	for i := range users {
		if users[i].Role == store.RoleAdmin && !users[i].Disabled {
			return &users[i], nil
		}
	}
	return nil, nil
}

// Authenticate accepts an API token (as the password, or as a Bearer token
// already extracted) or the scanner username and password.
func Authenticate(ctx context.Context, st *store.Store, username, password, bearer string) (*store.User, error) {
	try := func(token string) (*store.User, error) {
		u, err := UserFromToken(ctx, st, token)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		return u, nil
	}
	if u, err := try(bearer); u != nil || err != nil {
		return u, err
	}
	if u, err := try(password); u != nil || err != nil {
		return u, err
	}
	if strings.HasPrefix(username, auth.APITokenPrefix) {
		if u, err := try(username); u != nil || err != nil {
			return u, err
		}
	}
	return UserFromScanner(ctx, st, username, password)
}
