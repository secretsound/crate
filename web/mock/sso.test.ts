// @vitest-environment node
import { beforeEach, describe, expect, it } from 'vitest'
import { resetDb } from './db'
import { handle } from './handlers'
import { setMockSessionMethod } from './sso'

const BASE = 'http://localhost/api/v1'

async function call(method: string, path: string, body?: unknown): Promise<Response> {
  const init: RequestInit = { method, headers: { 'X-Requested-With': 'crate' } }
  if (body !== undefined) {
    init.body = JSON.stringify(body)
    init.headers = { ...init.headers, 'Content-Type': 'application/json' }
  }
  return handle(new Request(`${BASE}${path}`, init))
}

const json = async (res: Response) => (await res.json()) as Record<string, any>

beforeEach(() => {
  resetDb()
})

describe('mock single sign-on', () => {
  it('offers only the password form until SSO is configured and enabled', async () => {
    const before = await json(await call('GET', '/auth/providers'))
    expect(before).toEqual({ password: true, sso: { enabled: false, name: 'Single sign-on', skipLoginPage: false }, passkeys: true })

    const view = await json(await call('GET', '/admin/sso'))
    await call('PUT', '/admin/sso', { ...view, enabled: true, name: 'Sign in with Authentik', issuer: 'https://id.example.com', clientId: 'crate', clientSecret: 'x' })
    const after = await json(await call('GET', '/auth/providers'))
    expect(after.sso).toMatchObject({ enabled: true, name: 'Sign in with Authentik' })
  })

  it('never returns the client secret', async () => {
    const view = await json(await call('GET', '/admin/sso'))
    const saved = await json(await call('PUT', '/admin/sso', { ...view, clientSecret: 'top-secret' }))
    expect(saved.clientSecretSet).toBe(true)
    expect(JSON.stringify(saved)).not.toContain('top-secret')
  })

  it('refuses to disable password sign-in outside an SSO session', async () => {
    const view = await json(await call('GET', '/admin/sso'))
    const refused = await call('PUT', '/admin/sso', { ...view, disablePassword: true })
    expect(refused.status).toBe(409)
    expect((await json(refused)).error.code).toBe('sso_session_required')

    setMockSessionMethod('sso')
    const ok = await call('PUT', '/admin/sso', { ...view, disablePassword: true })
    expect(ok.status).toBe(200)
  })

  it('computes the redirect URL and tests discovery', async () => {
    const view = await json(await call('GET', '/admin/sso'))
    expect(view.redirectUrl).toMatch(/\/api\/v1\/auth\/oidc\/callback$/)
    const ok = await json(await call('POST', '/admin/sso/test', { issuer: 'https://id.example.com/' }))
    expect(ok.ok).toBe(true)
    expect(ok.discovery.tokenEndpoint).toBe('https://id.example.com/token')
    const bad = await json(await call('POST', '/admin/sso/test', { issuer: 'not a url' }))
    expect(bad.ok).toBe(false)
  })
})
