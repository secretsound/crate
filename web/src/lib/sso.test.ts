import { describe, expect, it } from 'vitest'
import type { Providers } from '@/api/sso'
import en from '@/locales/en.json'
import { loginPlan, safeRedirect, SSO_ERROR_CODES, ssoErrorKey } from './sso'

const providers = (over: Partial<Providers['sso']> = {}, password = true): Providers => ({
  password,
  passkeys: true,
  sso: { enabled: true, name: 'Sign in with Authentik', skipLoginPage: false, ...over },
})

describe('loginPlan', () => {
  it('shows only the password form while providers are unknown', () => {
    expect(loginPlan(undefined, {})).toEqual({ showPassword: true, showSSO: false, ssoName: 'Single sign-on', autoRedirect: false })
  })

  it('shows the SSO button above the password form when both are on', () => {
    const plan = loginPlan(providers(), {})
    expect(plan).toMatchObject({ showSSO: true, showPassword: true, ssoName: 'Sign in with Authentik', autoRedirect: false })
  })

  it('hides the password form when password sign-in is off', () => {
    expect(loginPlan(providers({}, false), {}).showPassword).toBe(false)
  })

  it('never hides the password form when SSO is not available', () => {
    const plan = loginPlan({ password: false, passkeys: true, sso: { enabled: false, name: '', skipLoginPage: false } }, {})
    expect(plan.showPassword).toBe(true)
    expect(plan.showSSO).toBe(false)
  })

  it('redirects automatically for ?sso=1', () => {
    expect(loginPlan(providers(), { sso: '1' }).autoRedirect).toBe(true)
    expect(loginPlan(providers({ enabled: false }), { sso: '1' }).autoRedirect).toBe(false)
  })

  it('skips the login page only when SSO is the only method', () => {
    expect(loginPlan(providers({ skipLoginPage: true }, true), {}).autoRedirect).toBe(false)
    expect(loginPlan(providers({ skipLoginPage: true }, false), {}).autoRedirect).toBe(true)
  })

  it('never redirects after a failure, an expired session or ?sso=0', () => {
    const only = providers({ skipLoginPage: true }, false)
    expect(loginPlan(only, { sso_error: 'denied' }).autoRedirect).toBe(false)
    expect(loginPlan(only, { expired: '1' }).autoRedirect).toBe(false)
    expect(loginPlan(only, { sso: '0' }).autoRedirect).toBe(false)
    expect(loginPlan(providers(), { sso: '1', sso_error: 'state' }).autoRedirect).toBe(false)
  })
})

describe('ssoErrorKey', () => {
  it('maps every server code to a translated message', () => {
    for (const code of SSO_ERROR_CODES) {
      const key = ssoErrorKey(code)!
      expect(key).toBe(`sso.errors.${code}`)
      expect((en.sso.errors as Record<string, string>)[code]).toBeTruthy()
    }
  })

  it('falls back to the generic message and ignores empty values', () => {
    expect(ssoErrorKey('<script>')).toBe('sso.errors.failed')
    expect(ssoErrorKey('')).toBeNull()
    expect(ssoErrorKey(undefined)).toBeNull()
  })
})

describe('safeRedirect', () => {
  it('keeps same-origin paths and rejects everything else', () => {
    expect(safeRedirect('/documents?tag=a')).toBe('/documents?tag=a')
    for (const bad of ['//evil.example', 'https://evil.example', '/\\evil', '/a\nb', 'javascript:alert(1)', '', undefined, 3]) {
      expect(safeRedirect(bad)).toBe('/')
    }
  })
})
