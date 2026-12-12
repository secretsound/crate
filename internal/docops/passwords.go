package docops

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// PasswordsSetting is the settings key holding the sealed password list.
const PasswordsSetting = "pdfPasswords"

// ErrNoSecretKey is returned when passwords can't be encrypted.
var ErrNoSecretKey = errors.New("no secret key is available to encrypt passwords")

// Passwords returns the saved PDF passwords (decrypted), for the pipeline
// to try on encrypted PDFs.
func (s *Service) Passwords(ctx context.Context) []string {
	if s.box == nil {
		return nil
	}
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return nil
	}
	raw, ok := settings[PasswordsSetting]
	if !ok {
		return nil
	}
	var sealed string
	if err := json.Unmarshal(raw, &sealed); err != nil || sealed == "" {
		return nil
	}
	var list []string
	if err := s.box.OpenJSON(sealed, &list); err != nil {
		s.log.Warn("saved PDF passwords could not be decrypted", "err", err)
		return nil
	}
	return list
}

// PasswordCount reports how many passwords are saved without revealing them.
func (s *Service) PasswordCount(ctx context.Context) int { return len(s.Passwords(ctx)) }

// SetPasswords replaces the saved password list (encrypted at rest).
func (s *Service) SetPasswords(ctx context.Context, list []string) error {
	clean := []string{}
	seen := map[string]bool{}
	for _, p := range list {
		if strings.TrimSpace(p) == "" || seen[p] {
			continue
		}
		seen[p] = true
		clean = append(clean, p)
	}
	if len(clean) == 0 {
		return s.store.PatchSettings(ctx, map[string]json.RawMessage{PasswordsSetting: json.RawMessage("null")})
	}
	if s.box == nil {
		return ErrNoSecretKey
	}
	sealed, err := s.box.SealJSON(clean)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(sealed)
	return s.store.PatchSettings(ctx, map[string]json.RawMessage{PasswordsSetting: b})
}

// AddPassword appends one password to the saved list.
func (s *Service) AddPassword(ctx context.Context, p string) error {
	return s.SetPasswords(ctx, append(s.Passwords(ctx), p))
}
