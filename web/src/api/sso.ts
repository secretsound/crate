import { apiUrl, http } from './client'
import type { ID, Items } from './types'

const enc = encodeURIComponent

export type SSORole = 'owner' | 'adult' | 'teen' | 'guest'

export interface GroupRole {
  group: string
  role: SSORole
}

/** What the login page needs to know; public. */
export interface Providers {
  password: boolean
  sso: { enabled: boolean; name: string; skipLoginPage: boolean }
  passkeys: boolean
}

/** Editable single sign-on settings (the client secret is write-only). */
export interface SSOConfig {
  enabled: boolean
  name: string
  issuer: string
  clientId: string
  scopes: string[]
  publicUrl: string
  caFile: string
  usernameClaim: string
  emailClaim: string
  nameClaim: string
  groupsClaim: string
  autoProvision: boolean
  defaultRole: SSORole
  defaultSpaceId: string
  groupRoles: GroupRole[]
  syncRoles: boolean
  requiredGroup: string
  allowedDomains: string[]
  linkByEmail: boolean
  disablePassword: boolean
  skipLoginPage: boolean
  rpLogout: boolean
}

/** Settings as returned by the server, with read-only status fields. */
export interface SSOView extends SSOConfig {
  clientSecretSet: boolean
  /** Fields fixed by CRATE_OIDC_* / crate.yaml; shown read-only. */
  locked: string[]
  /** The callback URL to register at the identity provider. */
  redirectUrl: string
  /** Enabled and complete enough to sign in with. */
  active: boolean
  passwordDisabled: boolean
  forcePassword: boolean
  /** This session is an owner's SSO session (needed to switch passwords off). */
  canDisablePassword: boolean
  sessionMethod: string
}

export interface SSOWrite extends SSOConfig {
  /** Empty keeps the stored secret. */
  clientSecret?: string
  clearClientSecret?: boolean
}

export interface SSODiscovery {
  issuer: string
  authorizationEndpoint: string
  tokenEndpoint: string
  userinfoEndpoint: string
  jwksUri: string
  endSessionEndpoint: string
  scopesSupported: string[]
  pkce: boolean
}

export type SSOTestResult = { ok: true; discovery: SSODiscovery } | { ok: false; error: string }

export interface LinkedIdentity {
  id: ID
  issuer: string
  email: string
  provisioned: boolean
  createdAt: string
  lastLoginAt: string | null
}

export interface IdentityList extends Items<LinkedIdentity> {
  enabled: boolean
  name: string
  hasPassword: boolean
}

export const sso = {
  providers: () => http.get<Providers>('/auth/providers', { silent401: true }),
  get: () => http.get<SSOView>('/admin/sso'),
  save: (body: SSOWrite) => http.put<SSOView>('/admin/sso', body),
  test: (body: { issuer: string; caFile: string }) => http.post<SSOTestResult>('/admin/sso/test', body),
  identities: () => http.get<IdentityList>('/auth/oidc/identities'),
  unlink: (id: ID) => http.delete(`/auth/oidc/identities/${enc(id)}`),
  /** Where the browser goes to start signing in (a full page navigation). */
  loginUrl: (next?: string) => apiUrl('/auth/oidc/login', { next }),
  /** Starts linking the provider account to the signed-in user. */
  linkUrl: () => apiUrl('/auth/oidc/link'),
}
