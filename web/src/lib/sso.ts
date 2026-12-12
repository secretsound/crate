import type { Providers } from '@/api/sso'

/** Failure codes the server puts in `?sso_error=` (see internal/api/sso.go). */
export const SSO_ERROR_CODES = [
  'failed',
  'not_configured',
  'rate_limited',
  'unreachable',
  'expired',
  'state',
  'denied',
  'nonce',
  'token',
  'exchange',
  'not_allowed',
  'disabled',
  'link_session',
  'email_unverified',
  'ambiguous',
  'no_account',
] as const

/** i18n key for a sign-in failure code; unknown codes fall back to the generic message. */
export function ssoErrorKey(code: unknown): string | null {
  if (typeof code !== 'string' || !code) return null
  return `sso.errors.${(SSO_ERROR_CODES as readonly string[]).includes(code) ? code : 'failed'}`
}

/** A same-origin path to return to after sign-in, or '/' when the value is unsafe. */
export function safeRedirect(value: unknown): string {
  if (typeof value !== 'string' || !value.startsWith('/')) return '/'
  if (value.startsWith('//') || value.includes('\\')) return '/'
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/.test(value)) return '/'
  return value
}

export interface LoginPlan {
  showPassword: boolean
  showSSO: boolean
  ssoName: string
  /** Leave for the identity provider immediately instead of showing the form. */
  autoRedirect: boolean
}

type Query = Record<string, unknown>

const one = (v: unknown) => (Array.isArray(v) ? v[0] : v)

/**
 * Decides what the login page shows. Without provider information (still
 * loading, or the call failed) the classic password form stays visible.
 * `?sso=1` forces the redirect, `?sso=0` always shows the page (the way back
 * in when "skip the login page" is on); an error or an expired session never
 * redirects, so the person can read what happened.
 */
export function loginPlan(providers: Providers | undefined, query: Query): LoginPlan {
  const sso = providers?.sso
  const showSSO = !!sso?.enabled
  const showPassword = providers ? providers.password || !showSSO : true
  const blocked = !!one(query.sso_error) || one(query.expired) === '1' || one(query.sso) === '0'
  const wants = one(query.sso) === '1' || (!!sso?.skipLoginPage && !showPassword)
  return {
    showPassword,
    showSSO,
    ssoName: sso?.name || 'Single sign-on',
    autoRedirect: showSSO && wants && !blocked,
  }
}
