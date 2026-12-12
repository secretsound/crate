import { db, liveDocs, onResetDb } from './db'

// Mock of spaces, share links, guests, audit, passkeys and source ownership
// (the Go server implements the real rules; this only keeps `deno task dev` usable).

type Handler = (req: Request, url: URL, params: string[]) => Response | Promise<Response>
type Route = (method: string, path: string, handler: Handler, isPublic?: boolean) => void

interface Helpers {
  json: (data: unknown, status?: number) => Response
  bad: (message: string) => Error
  notFound: (what?: string) => Error
  noContent: () => Response
}

interface MockSpace {
  id: string
  name: string
  kind: 'personal' | 'household' | 'custom'
  ownerUserId: string | null
  asnPrefix: string
  color: string
  createdAt: string
  members: { userId: string; username: string; displayName: string; role: 'viewer' | 'editor' | 'manager' }[]
}

const NOW = () => new Date().toISOString()
let seq = 1
const nid = (p: string) => `${p}_${(seq++).toString(36)}`

function seed() {
  const me = db.users[0]
  return {
    spaces: [
      { id: 'spc_household', name: 'Household', kind: 'household', ownerUserId: null, asnPrefix: '', color: '#6366f1', createdAt: '2024-01-06T10:12:00.000Z', members: [] },
      { id: 'spc_personal', name: 'Personal', kind: 'personal', ownerUserId: me?.id ?? 'usr_demo', asnPrefix: '', color: '#0ea5e9', createdAt: '2024-01-06T10:12:00.000Z', members: [] },
      { id: 'spc_biz', name: 'Morgan Consulting', kind: 'custom', ownerUserId: null, asnPrefix: 'BIZ-', color: '#f59e0b', createdAt: '2025-03-01T09:00:00.000Z', members: [] },
    ] as MockSpace[],
    active: null as string | null,
    shares: [] as Record<string, unknown>[],
    guests: [] as Record<string, unknown>[],
    receipts: [] as Record<string, unknown>[],
    audit: [] as Record<string, unknown>[],
    passkeys: [] as Record<string, unknown>[],
    sourceDefaults: {} as Record<string, unknown>,
    sourceAccess: {} as Record<string, unknown>,
  }
}

let state = seed()
onResetDb.push(() => {
  state = seed()
})

function record(action: string, documentId: string | null, data: Record<string, unknown> = {}) {
  const user = db.users[0]
  state.audit.unshift({
    id: nid('aud'),
    userId: user?.id ?? null,
    userName: user?.displayName || user?.username || '',
    action,
    entityType: documentId ? 'document' : 'system',
    entityId: documentId ?? '',
    documentId,
    data,
    ip: '192.168.1.20',
    userAgent: 'Mock browser',
    createdAt: NOW(),
  })
}

export function registerAccessRoutes(route: Route, { json, bad, notFound, noContent }: Helpers) {
  const body = async (req: Request) => (await req.json().catch(() => ({}))) as Record<string, unknown>
  const spaceOut = (s: MockSpace) => ({
    ...s,
    role: 'manager',
    documentCount: liveDocs().filter((d) => (d.spaceId ?? 'spc_household') === s.id).length,
  })

  route('GET', '/spaces', () => json({ items: state.spaces.map(spaceOut), activeSpaceId: state.active }))
  route('POST', '/spaces', async (req) => {
    const b = await body(req)
    const name = String(b.name ?? '').trim()
    if (!name) throw bad('name is required')
    const s: MockSpace = { id: nid('spc'), name, kind: 'custom', ownerUserId: null, asnPrefix: String(b.asnPrefix ?? ''), color: String(b.color ?? '#10b981'), createdAt: NOW(), members: [] }
    state.spaces.push(s)
    record('space.create', null, { name })
    return json(spaceOut(s), 201)
  })
  route('PATCH', '/spaces/:id', async (req, _u, [id]) => {
    const s = state.spaces.find((x) => x.id === id)
    if (!s) throw notFound('space')
    Object.assign(s, await body(req))
    return json(spaceOut(s))
  })
  route('DELETE', '/spaces/:id', (_r, _u, [id]) => {
    state.spaces = state.spaces.filter((x) => x.id !== id || x.kind !== 'custom')
    return noContent()
  })
  route('PUT', '/spaces/:id/members/:uid', async (req, _u, [id, uid]) => {
    const s = state.spaces.find((x) => x.id === id)
    const u = db.users.find((x) => x.id === uid)
    if (!s || !u) throw notFound('space')
    const role = String((await body(req)).role ?? 'viewer') as 'viewer'
    const m = s.members.find((x) => x.userId === uid)
    if (m) m.role = role
    else s.members.push({ userId: uid!, username: u.username, displayName: u.displayName ?? u.username, role })
    return noContent()
  })
  route('DELETE', '/spaces/:id/members/:uid', (_r, _u, [id, uid]) => {
    const s = state.spaces.find((x) => x.id === id)
    if (s) s.members = s.members.filter((m) => m.userId !== uid)
    return noContent()
  })
  route('GET', '/directory/users', () =>
    json({ items: db.users.map((u) => ({ id: u.id, username: u.username, displayName: u.displayName ?? u.username, familyRole: u.role === 'admin' ? 'owner' : 'adult' })) }),
  )
  route('PUT', '/auth/active-space', async (req) => {
    state.active = ((await body(req)).spaceId as string | null) ?? null
    return noContent()
  })
  route('POST', '/taxonomy/:table/:id/space', () => noContent())

  route('GET', '/access/source-defaults', () => json({ items: state.sourceDefaults }))
  route('PUT', '/access/source-defaults', async (req) => {
    state.sourceDefaults = (await body(req)) as Record<string, unknown>
    return json({ items: state.sourceDefaults })
  })
  route('GET', '/access/sources/:kind/:id', (_r, _u, [kind, id]) => json(state.sourceAccess[`${kind}/${id}`] ?? { ownerId: null, spaceId: null }))
  route('PUT', '/access/sources/:kind/:id', async (req, _u, [kind, id]) => {
    const key = `${kind}/${id}`
    state.sourceAccess[key] = { ...((state.sourceAccess[key] as object) ?? { ownerId: null, spaceId: null }), ...(await body(req)) }
    return noContent()
  })

  route('POST', '/auth/reauth', () => json({ validUntil: new Date(Date.now() + 5 * 60_000).toISOString() }))
  route('GET', '/auth/passkeys', () => json({ items: state.passkeys }))
  route('DELETE', '/auth/passkeys/:id', (_r, _u, [id]) => {
    state.passkeys = state.passkeys.filter((p) => p.id !== id)
    return noContent()
  })

  // share links
  route('GET', '/shares', (_r, url) => {
    const doc = url.searchParams.get('documentId')
    return json({ items: state.shares.filter((s) => !doc || s.documentId === doc) })
  })
  route('POST', '/shares', async (req) => {
    const b = await body(req)
    const days: Record<string, number> = { '1h': 1 / 24, '1d': 1, '7d': 7, '30d': 30 }
    const expiresIn = String(b.expiresIn ?? '7d')
    const token = Math.random().toString(36).slice(2, 12) + Math.random().toString(36).slice(2, 12)
    const doc = liveDocs().find((d) => d.id === b.documentId)
    const link = {
      id: nid('shr'),
      token,
      kind: b.kind ?? 'document',
      title: String(b.title || doc?.title || 'Shared items'),
      documentId: (b.documentId as string) ?? null,
      folderId: (b.folderId as string) ?? null,
      hasPassword: !!b.password,
      allowDownload: !!b.allowDownload,
      maxViews: Number(b.maxViews ?? 0),
      viewCount: 0,
      lastViewedAt: null,
      expiresAt: expiresIn === 'never' ? null : expiresIn === 'custom' ? (b.expiresAt as string) : new Date(Date.now() + (days[expiresIn] ?? 7) * 86_400_000).toISOString(),
      revokedAt: null,
      createdByName: db.users[0]?.displayName ?? 'You',
      createdAt: NOW(),
      itemCount: Array.isArray(b.documentIds) ? b.documentIds.length : 1,
      status: 'active',
      path: `/s/${token}`,
      documentTitle: doc?.title,
    }
    state.shares.unshift(link)
    record('document.share', (b.documentId as string) ?? null, { title: link.title, expires: link.expiresAt })
    return json(link, 201)
  })
  route('DELETE', '/shares/:id', (_r, url, [id]) => {
    const permanent = url.searchParams.get('permanent') === 'true'
    if (permanent) state.shares = state.shares.filter((s) => s.id !== id)
    else {
      const s = state.shares.find((x) => x.id === id)
      if (s) Object.assign(s, { revokedAt: NOW(), status: 'revoked' })
    }
    return noContent()
  })

  // guests
  const guestOut = (g: Record<string, unknown>) => ({ ...g, receiptCount: state.receipts.filter((r) => r.guestUserId === g.userId).length, lastAccessedAt: null })
  route('GET', '/guests', () => json({ items: state.guests.map(guestOut) }))
  route('POST', '/guests', async (req) => {
    const b = await body(req)
    const g = {
      userId: nid('usr'),
      email: String(b.email ?? ''),
      name: String(b.name ?? ''),
      note: String(b.note ?? ''),
      accessExpiresAt: new Date(Date.now() + Number(b.days ?? 14) * 86_400_000).toISOString(),
      revokedAt: null,
      createdAt: NOW(),
      status: 'active',
      grants: ((b.grants as { kind: string; targetId: string }[]) ?? []).map((x) => ({ ...x, level: 'view', targetName: liveDocs().find((d) => d.id === x.targetId)?.title ?? x.targetId })),
    }
    state.guests.unshift(g)
    record('guest.invite', null, { email: g.email })
    return json({ guest: guestOut(g), path: `/g/${nid('tok')}`, linkExpiresAt: new Date(Date.now() + 72 * 3_600_000).toISOString(), emailed: false, canEmail: false }, 201)
  })
  route('PATCH', '/guests/:id', async (req, _u, [id]) => {
    const g = state.guests.find((x) => x.userId === id)
    if (g) Object.assign(g, { accessExpiresAt: (await body(req)).expiresAt, status: 'active' })
    return noContent()
  })
  route('DELETE', '/guests/:id', (_r, _u, [id]) => {
    const g = state.guests.find((x) => x.userId === id)
    if (g) Object.assign(g, { revokedAt: NOW(), status: 'revoked' })
    return noContent()
  })
  route('POST', '/guests/:id/link', () => json({ path: `/g/${nid('tok')}`, linkExpiresAt: new Date(Date.now() + 72 * 3_600_000).toISOString(), emailed: false, canEmail: false }))
  route('GET', '/guests/:id/receipts', (_r, _u, [id]) => json({ items: state.receipts.filter((r) => r.guestUserId === id) }))

  // audit
  route('GET', '/audit', (_r, url) => {
    const action = url.searchParams.get('action')
    const doc = url.searchParams.get('documentId')
    const rows = state.audit.filter((e) => (!action || e.action === action) && (!doc || e.documentId === doc))
    const limit = Number(url.searchParams.get('limit') ?? 100)
    const offset = Number(url.searchParams.get('offset') ?? 0)
    return json({ items: rows.slice(offset, offset + limit), total: rows.length })
  })
  route('GET', '/audit/actions', () => json({ items: [...new Set(state.audit.map((e) => String(e.action)))].sort() }))
  route('GET', '/documents/:id/activity', (_r, _u, [id]) => {
    const rows = state.audit.filter((e) => e.documentId === id)
    return json({ items: rows, total: rows.length })
  })
}
