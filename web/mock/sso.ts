import { onResetDb } from './db'

// Mock of single sign-on settings and linked identities (the Go server does the
// real OpenID Connect work; this keeps `deno task dev` and the screenshots usable).

type Handler = (req: Request, url: URL, params: string[]) => Response | Promise<Response>
type Route = (method: string, path: string, handler: Handler, isPublic?: boolean) => void

interface Helpers {
  json: (data: unknown, status?: number) => Response
  bad: (message: string) => Error
  notFound: (what?: string) => Error
  noContent: () => Response
}

function seed() {
  return {
    config: {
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
      groupRoles: [] as { group: string; role: string }[],
      syncRoles: false,
      requiredGroup: '',
      allowedDomains: [] as string[],
      linkByEmail: false,
      disablePassword: false,
      skipLoginPage: false,
      rpLogout: false,
    },
    secretSet: false,
    locked: [] as string[],
    /** The mock session counts as a password session unless a test flips this. */
    sessionMethod: 'password',
    identities: [] as { id: string; issuer: string; email: string; provisioned: boolean; createdAt: string; lastLoginAt: string | null }[],
  }
}

let state = seed()
onResetDb.push(() => {
  state = seed()
})

/** Test hook: pretend the signed-in session came from SSO (or not). */
export function setMockSessionMethod(method: string) {
  state.sessionMethod = method
}

const origin = () => (globalThis as { location?: Location }).location?.origin ?? 'http://localhost:5173'

export function registerSSORoutes(route: Route, { json, noContent }: Helpers) {
  const body = async (req: Request) => (await req.json().catch(() => ({}))) as Record<string, any>
  const configured = () => !!state.config.issuer && !!state.config.clientId
  const active = () => state.config.enabled && configured()
  const view = () => ({
    ...state.config,
    clientSecretSet: state.secretSet,
    locked: state.locked,
    redirectUrl: `${(state.config.publicUrl || origin()).replace(/\/$/, '')}/api/v1/auth/oidc/callback`,
    active: active(),
    passwordDisabled: active() && state.config.disablePassword,
    forcePassword: false,
    canDisablePassword: state.sessionMethod === 'sso',
    sessionMethod: state.sessionMethod,
  })
  const err = (status: number, code: string, message: string) => json({ error: { code, message } }, status)

  route(
    'GET',
    '/auth/providers',
    () =>
      json({
        password: !(active() && state.config.disablePassword),
        sso: { enabled: active(), name: state.config.name, skipLoginPage: active() && state.config.skipLoginPage },
        passkeys: true,
      }),
    true,
  )

  route('GET', '/admin/sso', () => json(view()))
  route('PUT', '/admin/sso', async (req) => {
    const b = await body(req)
    if (b.disablePassword && !state.config.disablePassword && state.sessionMethod !== 'sso') {
      return err(409, 'sso_session_required', 'Sign in with single sign-on as an owner first; password login can only be turned off from a session that signed in through SSO')
    }
    const { clientSecret, clearClientSecret, ...rest } = b
    for (const key of Object.keys(state.config) as (keyof typeof state.config)[]) {
      if (key in rest && !state.locked.includes(key)) (state.config as Record<string, unknown>)[key] = rest[key]
    }
    if (clientSecret) state.secretSet = true
    if (clearClientSecret) state.secretSet = false
    return json(view())
  })
  route('POST', '/admin/sso/test', async (req) => {
    const b = await body(req)
    const issuer = String(b.issuer || state.config.issuer || '').replace(/\/$/, '')
    if (!/^https?:\/\/[^/]+/.test(issuer)) return json({ ok: false, error: 'the issuer must be a full URL such as https://auth.example.com/application/o/crate' })
    if (issuer.includes('unreachable')) return json({ ok: false, error: `could not reach ${issuer}/.well-known/openid-configuration: connection refused` })
    return json({
      ok: true,
      discovery: {
        issuer,
        authorizationEndpoint: `${issuer}/authorize`,
        tokenEndpoint: `${issuer}/token`,
        userinfoEndpoint: `${issuer}/userinfo`,
        jwksUri: `${issuer}/jwks`,
        endSessionEndpoint: `${issuer}/end-session`,
        scopesSupported: ['openid', 'profile', 'email', 'groups'],
        pkce: true,
      },
    })
  })

  route('GET', '/auth/oidc/identities', () => json({ items: state.identities, enabled: active(), name: state.config.name, hasPassword: true }))
  route('DELETE', '/auth/oidc/identities/:id', (_r, _u, [id]) => {
    state.identities = state.identities.filter((i) => i.id !== id)
    return noContent()
  })
}
