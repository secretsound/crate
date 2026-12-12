import { flushPromises, mount } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/i18n'

const sso = vi.hoisted(() => ({ get: vi.fn(), save: vi.fn(), test: vi.fn(), providers: vi.fn(), identities: vi.fn(), unlink: vi.fn() }))
vi.mock('@/api/sso', async (orig) => ({ ...(await orig<typeof import('@/api/sso')>()), sso }))
vi.mock('@/api/access', async (orig) => ({
  ...(await orig<typeof import('@/api/access')>()),
  spaces: { list: vi.fn().mockResolvedValue({ items: [{ id: 'spc_1', name: 'Household' }], activeSpaceId: null }) },
}))

import SSOPage from './SSOPage.vue'

const view = (over: Record<string, unknown> = {}) => ({
  enabled: false,
  name: 'Single sign-on',
  issuer: '',
  clientId: '',
  scopes: ['openid', 'profile', 'email', 'groups'],
  publicUrl: '',
  caFile: '',
  usernameClaim: 'preferred_username',
  emailClaim: 'email',
  nameClaim: 'name',
  groupsClaim: 'groups',
  autoProvision: true,
  defaultRole: 'adult',
  defaultSpaceId: '',
  groupRoles: [],
  syncRoles: false,
  requiredGroup: '',
  allowedDomains: [],
  linkByEmail: false,
  disablePassword: false,
  skipLoginPage: false,
  rpLogout: false,
  clientSecretSet: false,
  locked: [],
  redirectUrl: 'https://crate.example.com/crate/api/v1/auth/oidc/callback',
  active: false,
  passwordDisabled: false,
  forcePassword: false,
  canDisablePassword: false,
  sessionMethod: 'password',
  ...over,
})

function show() {
  return mount(SSOPage, {
    attachTo: document.body,
    global: { plugins: [i18n, [VueQueryPlugin, { queryClient: new QueryClient({ defaultOptions: { queries: { retry: false } } }) }]] },
  })
}

beforeEach(() => {
  vi.clearAllMocks()
  document.body.innerHTML = ''
  sso.get.mockResolvedValue(view())
  sso.save.mockImplementation(async (body: Record<string, unknown>) => view({ ...body, clientSecretSet: !!body.clientSecret }))
})

describe('SSOPage', () => {
  it('shows the redirect URL read-only and the empty-state steps', async () => {
    const w = show()
    await flushPromises()
    const input = w.get('[data-testid="sso-redirect-url"]').element as HTMLInputElement
    expect(input.value).toBe('https://crate.example.com/crate/api/v1/auth/oidc/callback')
    expect(input.readOnly).toBe(true)
    expect(w.get('[data-testid="sso-status"]').text()).toBe('Not set up')
    expect(w.find('[data-testid="sso-empty"]').exists()).toBe(true)
  })

  it('copies the redirect URL', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const w = show()
    await flushPromises()
    await w.get('[data-testid="sso-copy"]').trigger('click')
    expect(writeText).toHaveBeenCalledWith('https://crate.example.com/crate/api/v1/auth/oidc/callback')
  })

  it('only sends the client secret when one was typed', async () => {
    sso.get.mockResolvedValue(view({ issuer: 'https://id.example.com', clientId: 'crate', clientSecretSet: true }))
    const w = show()
    await flushPromises()
    expect((w.get('[data-testid="sso-secret"]').element as HTMLInputElement).placeholder).toContain('stored')
    await w.get('[data-testid="sso-save"]').trigger('click')
    await flushPromises()
    expect(sso.save.mock.calls[0]![0].clientSecret).toBeUndefined()

    await w.get('[data-testid="sso-secret"]').setValue('s3cret')
    await w.get('[data-testid="sso-save"]').trigger('click')
    await flushPromises()
    expect(sso.save.mock.calls[1]![0].clientSecret).toBe('s3cret')
  })

  it('reports discovery results and failures', async () => {
    sso.get.mockResolvedValue(view({ issuer: 'https://id.example.com', clientId: 'crate' }))
    sso.test.mockResolvedValueOnce({
      ok: true,
      discovery: {
        issuer: 'https://id.example.com',
        authorizationEndpoint: 'https://id.example.com/authorize',
        tokenEndpoint: 'https://id.example.com/token',
        userinfoEndpoint: '',
        jwksUri: 'https://id.example.com/jwks',
        endSessionEndpoint: '',
        scopesSupported: [],
        pkce: true,
      },
    })
    const w = show()
    await flushPromises()
    await w.get('[data-testid="sso-test"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="sso-test-ok"]').text()).toContain('https://id.example.com/token')

    sso.test.mockResolvedValueOnce({ ok: false, error: 'connection refused' })
    await w.get('[data-testid="sso-test"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="sso-test-fail"]').text()).toContain('connection refused')
  })

  it('keeps "Disable password sign-in" off until an owner signed in with SSO', async () => {
    const w = show()
    await flushPromises()
    const sw = () => w.get('[data-testid="sso-disable-password"]')
    expect(sw().attributes('disabled')).toBeDefined()
    expect(w.find('[data-testid="sso-guard-hint"]').exists()).toBe(true)

    sso.get.mockResolvedValue(view({ canDisablePassword: true, sessionMethod: 'sso' }))
    const w2 = show()
    await flushPromises()
    expect(w2.get('[data-testid="sso-disable-password"]').attributes('disabled')).toBeUndefined()
    expect(w2.find('[data-testid="sso-guard-hint"]').exists()).toBe(false)
  })

  it('shows fields fixed by the environment as read-only', async () => {
    sso.get.mockResolvedValue(view({ issuer: 'https://id.example.com', clientId: 'crate', locked: ['issuer', 'clientSecret'] }))
    const w = show()
    await flushPromises()
    expect(w.find('[data-testid="sso-locked-note"]').exists()).toBe(true)
    expect((w.get('#sso-issuer').element as HTMLInputElement).disabled).toBe(true)
    expect((w.get('[data-testid="sso-secret"]').element as HTMLInputElement).disabled).toBe(true)
    expect((w.get('#sso-client-id').element as HTMLInputElement).disabled).toBe(false)
  })

  it('explains the safety guard when the server refuses', async () => {
    sso.get.mockResolvedValue(view({ canDisablePassword: true }))
    const { ApiError } = await import('@/api')
    sso.save.mockRejectedValueOnce(new ApiError(409, 'sso_session_required', 'raw english'))
    const w = show()
    await flushPromises()
    await w.get('[data-testid="sso-save"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="sso-error"]').text()).toContain('single sign-on as an owner')
  })
})
