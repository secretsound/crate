package auth

import (
	"context"
	"errors"
)

// ErrOIDCNotConfigured is returned while SSO is not implemented/configured.
var ErrOIDCNotConfigured = errors.New("auth: OIDC is not configured")

// Identity is the subset of OIDC claims Crate maps onto a local user.
type Identity struct {
	Subject     string
	Username    string
	Email       string
	DisplayName string
	Groups      []string
}

// OIDCProvider performs an OpenID Connect authorization-code login.
//
// TODO: implement with github.com/coreos/go-oidc (Authentik, Authelia,
// Keycloak), map groups to roles and auto-provision users.
type OIDCProvider interface {
	// AuthURL returns the provider redirect URL for the given state/nonce.
	AuthURL(state, nonce string) string
	// Exchange validates the callback code and returns the identity.
	Exchange(ctx context.Context, code, nonce string) (*Identity, error)
}

// DisabledOIDC is the default provider when SSO is not configured.
type DisabledOIDC struct{}

func (DisabledOIDC) AuthURL(string, string) string { return "" }

func (DisabledOIDC) Exchange(context.Context, string, string) (*Identity, error) {
	return nil, ErrOIDCNotConfigured
}
