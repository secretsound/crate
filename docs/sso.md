# Single sign-on (OpenID Connect)

Crate can sign people in with an OpenID Connect provider (Authentik, Authelia,
Keycloak, Pocket ID, and others). The flow is the authorization code flow with
PKCE. The redirect URI to register at the provider is:

```
https://<your-crate-host>/api/v1/auth/oidc/callback
```

Include `CRATE_BASE_PATH` when Crate is served under a sub-path. Set
`CRATE_OIDC_PUBLIC_URL` (or the public URL in the admin settings) when the
address Crate sees is not the address users use.

Requested scopes default to `openid profile email groups`. Claims default to
`preferred_username`, `email`, `name` and `groups`.

New users can be created on first login (on by default) as adults, in a space
you choose. Map provider groups to the owner, adult, teen and guest roles, and
optionally re-apply that mapping on every login. You can require a group or
limit sign-in to email domains.

Linking an SSO identity to an existing local user by verified email is off by
default. Identities are otherwise linked by the provider's subject (`sub`).

The client secret is sealed at rest and is never returned by the settings API.
Values set in `crate.yaml` or the environment override the database and show
as locked in the UI.

## Set up a provider

In every case, register the redirect URI above, keep the scopes at
`openid profile email groups`, and copy the issuer URL, client ID and client
secret into Admin > Single sign-on. Press **Test discovery** before you save.
Create the groups `crate-admins` (owner), `crate-family` (adult), `crate-teens`
(teen) and `crate-guests` (guest) at the provider if you want roles to follow
groups.

**Authentik.** Applications > Create with provider > OAuth2/OpenID Provider.
Client type Confidential, redirect URI set to the callback above (strict
matching), scopes email, openid and profile (the profile mapping includes
`groups`). The issuer is `https://auth.example.com/application/o/<slug>/` with
the application slug.

**Authelia.** Add a client under `identity_providers.oidc.clients`:

```yaml
- client_id: crate
  client_name: Crate
  client_secret: '$pbkdf2-sha512$...'   # hash made with `authelia crypto hash generate`
  public: false
  authorization_policy: one_factor
  redirect_uris:
    - https://crate.example.com/api/v1/auth/oidc/callback
  scopes: [openid, profile, email, groups]
```

The issuer is the base address of Authelia, for example
`https://auth.example.com`. Give Crate the plain (unhashed) secret.

**Keycloak.** In the realm, create a client with OpenID Connect and Client
authentication on, Standard flow on, and the callback as a valid redirect URI.
Keycloak does not put groups in the token by default: under Client scopes add a
mapper of type Group Membership, token claim name `groups`, Full group path
off, and add that scope to the client. The issuer is
`https://keycloak.example.com/realms/<realm>`.

**Pocket ID.** OIDC Clients > Add client, callback URL as above, then copy the
client ID and secret. The issuer is the base address of Pocket ID, for example
`https://id.example.com`. Allow the user groups on the client and Pocket ID
includes their names in the `groups` claim.

## Environment variables

| Variable | Purpose |
| --- | --- |
| `CRATE_OIDC_ENABLED` | Turn SSO on |
| `CRATE_OIDC_NAME` | Button label, default "Single sign-on" |
| `CRATE_OIDC_ISSUER` | Issuer URL (discovery) |
| `CRATE_OIDC_CLIENT_ID` / `CRATE_OIDC_CLIENT_SECRET` | Client credentials |
| `CRATE_OIDC_SCOPES` | Comma-separated scopes |
| `CRATE_OIDC_PUBLIC_URL` | External base URL |
| `CRATE_OIDC_CA_FILE` | PEM bundle for a private CA (or use `SSL_CERT_FILE`) |
| `CRATE_OIDC_USERNAME_CLAIM` / `_EMAIL_` / `_NAME_` / `_GROUPS_` | Claim names |
| `CRATE_OIDC_AUTO_PROVISION` | Create users on first login |
| `CRATE_OIDC_DEFAULT_ROLE` | Role for new users (`adult` by default) |
| `CRATE_OIDC_ADMIN_GROUP` / `_ADULT_` / `_TEEN_` / `_GUEST_` | Group-to-role shortcuts |
| `CRATE_OIDC_SYNC_ROLES` | Re-apply the group mapping on each login |
| `CRATE_OIDC_REQUIRED_GROUP` | Group a user must belong to |
| `CRATE_OIDC_ALLOWED_DOMAINS` | Comma-separated email domains |
| `CRATE_OIDC_LINK_BY_EMAIL` | Link to a local user by verified email |
| `CRATE_OIDC_DISABLE_PASSWORD` | Hide password sign-in |

## Provider with a private or self-signed certificate

When the identity provider uses a certificate from your own CA, mount the CA
file into the container and point Crate at it:

```sh
podman run ... -v ~/crate-certs/home-ca.pem:/certs/home-ca.pem:ro,Z \
  -e CRATE_OIDC_CA_FILE=/certs/home-ca.pem crate:dev
```

The CA file can also be set in Admin > Single sign-on. `SSL_CERT_FILE` works
too. Without this, Test discovery reports a certificate error.

## Lockout

Password sign-in stays available until an owner has signed in with SSO and
then turns "Disable password login" on. If the provider is down afterwards:

```sh
crate auth enable-password --user NAME
```

That turns password sign-in back on. If the account was created by SSO and has
no password, the command sets one (from `--password`, `CRATE_NEW_PASSWORD`, or
a prompt). Starting Crate with `CRATE_FORCE_PASSWORD_LOGIN=true` also shows
the password form for that process.

API tokens, passkeys and guest magic links keep working either way.
