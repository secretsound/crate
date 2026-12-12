import { db } from './db'

type Handler = (req: Request, url: URL, params: string[]) => Response | Promise<Response>
type Route = (method: string, path: string, handler: Handler, isPublic?: boolean) => void

interface Helpers {
  json: (data: unknown, status?: number) => Response
  bad: (message: string) => Error
  notFound: (what?: string) => Error
  noContent: () => Response
}

const now = () => new Date().toISOString()
let seq = 100
const nid = (p: string) => `${p}_${++seq}`

interface Caps {
  version: string
  makeAndModel: string
  platen: Input | null
  feeder: Input | null
  feederDuplex: Input | null
}
interface Input {
  minWidth: number
  maxWidth: number
  minHeight: number
  maxHeight: number
  colorModes: string[]
  resolutions: number[]
  formats: string[]
}

const input: Input = {
  minWidth: 16,
  maxWidth: 2550,
  minHeight: 16,
  maxHeight: 3508,
  colorModes: ['color', 'gray', 'bw'],
  resolutions: [150, 200, 300, 600],
  formats: ['pdf', 'jpeg'],
}
const caps: Caps = { version: '2.63', makeAndModel: 'Brother MFC-L8690CDW', platen: input, feeder: input, feederDuplex: null }

interface Scanner {
  id: string
  name: string
  address: string
  capabilities: Caps | null
  profiles: Profile[]
  busy: boolean
}
interface Profile {
  id: string
  scannerId: string
  name: string
  source: 'flatbed' | 'adf'
  duplex: boolean
  dpi: number
  colorMode: 'color' | 'gray' | 'bw'
  format: 'pdf' | 'jpeg'
  folderId: string | null
  documentTypeId: string | null
  tagIds: string[]
  entityIds: string[]
}

const scanners: Scanner[] = [
  {
    id: 'scn_office',
    name: 'Office printer',
    address: 'http://192.168.1.40/eSCL',
    capabilities: caps,
    busy: false,
    profiles: [
      { id: 'prf_mail', scannerId: 'scn_office', name: 'Mail, duplex 300 dpi', source: 'adf', duplex: true, dpi: 300, colorMode: 'gray', format: 'pdf', folderId: null, documentTypeId: null, tagIds: [], entityIds: [] },
      { id: 'prf_photo', scannerId: 'scn_office', name: 'Receipt on glass', source: 'flatbed', duplex: false, dpi: 200, colorMode: 'color', format: 'pdf', folderId: 'fld_receipts', documentTypeId: null, tagIds: [], entityIds: [] },
    ],
  },
]

const jobs = new Map<string, Record<string, unknown>>()
const covers: Record<string, unknown>[] = []
const locations = [
  { id: 'loc_1', name: 'Box 1', documentCount: 14, createdAt: '2025-02-01T10:00:00Z' },
  { id: 'loc_2', name: 'Box 3', documentCount: 9, createdAt: '2025-02-01T10:00:00Z' },
  { id: 'loc_3', name: 'Filing cabinet, drawer 2', documentCount: 31, createdAt: '2025-02-02T10:00:00Z' },
]

const tg = {
  enabled: false,
  hasToken: false,
  botUsername: '',
  lastError: '',
  updatedAt: now(),
  allowed: [] as Record<string, unknown>[],
}

type Basis = 'documentDate' | 'added'
type Act = 'trash' | 'review' | 'notify'
interface Policy {
  id: string
  kindId: string
  kindName: string
  keepYears: number
  basis: Basis
  action: Act
  paperDefault: string
  note: string
  createdAt: string
  updatedAt: string
}
const policies: Policy[] = []
const retention = { enabled: false, lastRun: null as unknown }

const presets = [
  {
    id: 'us',
    name: 'United States',
    disclaimer: 'General guidance, not legal advice.',
    rules: [
      { kind: 'Tax return', keepYears: 7, basis: 'documentDate', action: 'review', paper: 'keep_original', note: 'IRS: generally 3 years, up to 7 in some cases.' },
      { kind: 'Receipt', keepYears: 3, basis: 'documentDate', action: 'trash', paper: 'shred_ok', note: '' },
      { kind: 'Deed', keepYears: 0, basis: 'documentDate', action: 'notify', paper: 'keep_original', note: 'Keep permanently.' },
    ],
  },
  {
    id: 'uk',
    name: 'United Kingdom',
    disclaimer: 'General guidance, not legal advice.',
    rules: [{ kind: 'Tax return', keepYears: 6, basis: 'documentDate', action: 'review', paper: 'keep_original', note: 'HMRC: usually 5 years after the filing date.' }],
  },
  {
    id: 'de',
    name: 'Germany',
    disclaimer: 'General guidance, not legal advice.',
    rules: [{ kind: 'Invoice', keepYears: 10, basis: 'documentDate', action: 'review', paper: 'shred_ok', note: 'Handelsrecht / AO: 8 to 10 years.' }],
  },
]

function startJob(profile: Profile, sc: Scanner) {
  const job: Record<string, unknown> = {
    id: nid('job'), scannerId: sc.id, scannerName: sc.name, profileId: profile.id, profileName: profile.name,
    state: 'scanning', message: '', pages: 0, documentIds: [], startedAt: now(), finishedAt: null,
  }
  jobs.set(job.id as string, job)
  setTimeout(() => ((job.state = 'processing'), (job.pages = 3)), 1200)
  setTimeout(() => ((job.state = 'done'), (job.finishedAt = now()), (job.documentIds = [db.docs[0]?.id ?? 'doc_1'])), 2200)
  return job
}

export function registerCaptureRoutes(route: Route, h: Helpers) {
  // locations and archive numbers
  route('GET', '/locations', (_r, url) => {
    const q = (url.searchParams.get('q') ?? '').toLowerCase()
    return h.json({ items: locations.filter((l) => l.name.toLowerCase().includes(q)) })
  })
  route('POST', '/locations', async (req) => {
    const { name } = (await req.json()) as { name: string }
    const loc = { id: nid('loc'), name, documentCount: 0, createdAt: now() }
    locations.push(loc)
    return h.json(loc, 201)
  })
  route('GET', '/asn/next', () => h.json({ asn: Math.max(0, ...db.docs.map((d) => d.asn ?? 0)) + 1 }))
  route('GET', '/asn/free', (_r, url) => {
    const used = new Set(db.docs.map((d) => d.asn))
    const from = Number(url.searchParams.get('from') ?? 1)
    const limit = Number(url.searchParams.get('limit') ?? 100)
    const items: number[] = []
    for (let n = from; items.length < limit; n++) if (!used.has(n)) items.push(n)
    return h.json({ items })
  })
  route('GET', '/asn/:n', (_r, _u, p) => {
    const d = db.docs.find((x) => String(x.asn) === p[0])
    if (!d) throw h.notFound('Archive number')
    return h.json({ id: d.id, title: d.title, asn: d.asn })
  })

  // cover sheets
  route('GET', '/cover-sheets', () => h.json({ items: covers }))
  route('POST', '/cover-sheets', async (req) => {
    const b = (await req.json()) as Record<string, any>
    if (!b.name) throw h.bad('name is required')
    const token = Math.random().toString(36).slice(2, 12)
    const sheet = {
      id: nid('cvr'), token, payload: `CRATE-COVER:${token}`, name: b.name, folderId: b.folderId ?? null, documentTypeId: b.documentTypeId ?? null,
      tagIds: b.tagIds ?? [], entityIds: b.entityIds ?? [], location: b.location ?? '', oneTime: !!b.oneTime, useCount: 0, usedAt: null,
      expiresAt: b.expiresInDays ? new Date(Date.now() + b.expiresInDays * 864e5).toISOString() : null, status: 'active', createdAt: now(),
    }
    covers.unshift(sheet)
    return h.json(sheet, 201)
  })
  route('DELETE', '/cover-sheets/:id', (_r, _u, p) => {
    const i = covers.findIndex((c) => c.id === p[0])
    if (i >= 0) covers.splice(i, 1)
    return h.noContent()
  })

  // retention
  route('GET', '/retention/policies', () => h.json({ items: policies }))
  route('PUT', '/retention/policies/:kind', async (req, _u, p) => {
    const b = (await req.json()) as Partial<Policy>
    const kind = db.documentTypes.find((k) => k.id === p[0])
    if (!kind) throw h.notFound('Kind')
    let pol = policies.find((x) => x.kindId === kind.id)
    if (!pol) policies.push((pol = { id: nid('ret'), kindId: kind.id, kindName: kind.name, keepYears: 0, basis: 'documentDate', action: 'review', paperDefault: '', note: '', createdAt: now(), updatedAt: now() }))
    Object.assign(pol, { keepYears: b.keepYears ?? 0, basis: b.basis ?? 'documentDate', action: b.action ?? 'review', paperDefault: b.paperDefault ?? '', note: b.note ?? '', updatedAt: now() })
    return h.json(pol)
  })
  route('DELETE', '/retention/policies/:kind', (_r, _u, p) => {
    const i = policies.findIndex((x) => x.kindId === p[0])
    if (i >= 0) policies.splice(i, 1)
    return h.noContent()
  })
  route('GET', '/retention/presets', () => h.json({ items: presets }))
  route('POST', '/retention/presets/:id/apply', (_r, _u, p) => {
    const preset = presets.find((x) => x.id === p[0])
    if (!preset) throw h.notFound('Preset')
    let created = 0
    for (const rule of preset.rules) {
      const kind = db.documentTypes.find((k) => k.name.toLowerCase() === rule.kind.toLowerCase())
      if (!kind || policies.some((x) => x.kindId === kind.id)) continue
      policies.push({ id: nid('ret'), kindId: kind.id, kindName: kind.name, keepYears: rule.keepYears, basis: rule.basis as Basis, action: rule.action as Act, paperDefault: rule.paper, note: rule.note, createdAt: now(), updatedAt: now() })
      created++
    }
    return h.json({ created, updated: 0, skipped: preset.rules.length - created, kindsCreated: 0 })
  })
  route('GET', '/retention/preview', () => h.json({ enabled: retention.enabled, total: 0, kinds: [], items: [], truncated: false }))
  route('GET', '/retention/settings', () => h.json({ enabled: retention.enabled, lastRun: retention.lastRun, lowResource: false, disclaimer: 'Presets are general guidance, not legal advice.' }))
  route('PUT', '/retention/settings', async (req) => {
    const b = (await req.json()) as { enabled: boolean; confirm: boolean }
    if (b.enabled && !b.confirm) throw h.bad('confirmation is required to turn retention on')
    retention.enabled = b.enabled
    return h.json({ enabled: retention.enabled, lastRun: retention.lastRun })
  })
  route('POST', '/retention/run', () => {
    const r = { at: now(), trashed: 0, reviewed: 0, notified: 0, failed: 0, more: false }
    retention.lastRun = r
    return h.json(r)
  })
  route('GET', '/retention/flags', () => h.json({ items: [] }))
  route('POST', '/retention/flags/:id/keep', () => h.noContent())

  // network scanners
  route('GET', '/scanners', () => h.json({ items: scanners }))
  route('GET', '/scanners/discover', () => h.json({ items: [{ name: 'Brother MFC-L8690CDW', model: 'MFC-L8690CDW', address: 'http://192.168.1.40/eSCL' }] }))
  route('POST', '/scanners/probe', async (req) => {
    const { address } = (await req.json()) as { address: string }
    if (!/^(https?:\/\/)?[\w.-]+(:\d+)?(\/.*)?$/.test(address ?? '')) throw h.bad('that is not a valid address')
    return h.json({ address, capabilities: caps })
  })
  route('POST', '/scanners', async (req) => {
    const b = (await req.json()) as { name?: string; address: string }
    const sc: Scanner = { id: nid('scn'), name: b.name || 'Network scanner', address: b.address, capabilities: caps, profiles: [], busy: false }
    scanners.push(sc)
    return h.json(sc, 201)
  })
  route('PATCH', '/scanners/:id', async (req, _u, p) => {
    const sc = scanners.find((s) => s.id === p[0])
    if (!sc) throw h.notFound('Scanner')
    sc.name = ((await req.json()) as { name: string }).name
    return h.json(sc)
  })
  route('POST', '/scanners/:id/refresh', (_r, _u, p) => h.json(scanners.find((s) => s.id === p[0])))
  route('DELETE', '/scanners/:id', (_r, _u, p) => {
    const i = scanners.findIndex((s) => s.id === p[0])
    if (i >= 0) scanners.splice(i, 1)
    return h.noContent()
  })
  route('GET', '/scanners/:id/status', () => h.json({ online: true, state: 'Idle', adfState: 'ScannerAdfLoaded' }))
  route('POST', '/scan-profiles', async (req) => {
    const b = (await req.json()) as Omit<Profile, 'id'>
    const sc = scanners.find((s) => s.id === b.scannerId)
    if (!sc) throw h.notFound('Scanner')
    const p: Profile = { ...b, id: nid('prf') }
    sc.profiles.push(p)
    return h.json(p, 201)
  })
  route('PATCH', '/scan-profiles/:id', async (req, _u, p) => {
    for (const sc of scanners) {
      const prof = sc.profiles.find((x) => x.id === p[0])
      if (prof) return h.json(Object.assign(prof, await req.json()))
    }
    throw h.notFound('Profile')
  })
  route('DELETE', '/scan-profiles/:id', (_r, _u, p) => {
    for (const sc of scanners) sc.profiles = sc.profiles.filter((x) => x.id !== p[0])
    return h.noContent()
  })
  route('POST', '/scans', async (req) => {
    const { profileId } = (await req.json()) as { profileId: string }
    for (const sc of scanners) {
      const prof = sc.profiles.find((x) => x.id === profileId)
      if (prof) return h.json(startJob(prof, sc), 201)
    }
    throw h.notFound('Profile')
  })
  route('GET', '/scans', () => h.json({ items: [...jobs.values()] }))
  route('GET', '/scans/:id', (_r, _u, p) => {
    const j = jobs.get(p[0]!)
    if (!j) throw h.notFound('Scan')
    return h.json(j)
  })
  route('POST', '/scans/:id/cancel', (_r, _u, p) => {
    const j = jobs.get(p[0]!)
    if (!j) throw h.notFound('Scan')
    j.state = 'canceled'
    return h.json(j)
  })
  route('POST', '/scans/:id/continue', (_r, _u, p) => h.json(jobs.get(p[0]!)))

  // Telegram
  const state = () => ({ config: { enabled: tg.enabled, hasToken: tg.hasToken, botUsername: tg.botUsername, lastError: tg.lastError, updatedAt: tg.updatedAt }, allowed: tg.allowed })
  route('GET', '/sources/telegram', () => h.json(state()))
  route('PUT', '/sources/telegram', async (req) => {
    const b = (await req.json()) as { token?: string; enabled?: boolean }
    if (b.token) ((tg.hasToken = true), (tg.botUsername = 'crate_inbox_bot'))
    if (typeof b.enabled === 'boolean') tg.enabled = b.enabled && tg.hasToken
    return h.json(state())
  })
  route('DELETE', '/sources/telegram/token', () => {
    Object.assign(tg, { hasToken: false, enabled: false, botUsername: '' })
    return h.json(state())
  })
  route('POST', '/sources/telegram/allowed', async (req) => {
    const b = (await req.json()) as { telegramId: number; label: string; userId: string }
    const u = db.users.find((x) => x.id === b.userId)
    const a = { id: nid('tga'), telegramId: b.telegramId, label: b.label, userId: b.userId, username: u?.username ?? '', createdAt: now() }
    tg.allowed.push(a)
    return h.json(a, 201)
  })
  route('DELETE', '/sources/telegram/allowed/:id', (_r, _u, p) => {
    tg.allowed = tg.allowed.filter((a) => a.id !== p[0])
    return h.noContent()
  })

  // scan to folder
  route('GET', '/sources/scan-to-folder', () =>
    h.json({
      consume: { enabled: true, dir: '/data/consume', subdirsAsFolders: false },
      smb: { share: 'crate', port: 445, composeFile: 'docker/compose.smb.yaml' },
      webdav: { path: '/dav/inbox', scannerReady: true, username: 'scanner' },
      ftp: { enabled: false, port: 2121, publicHost: '', listening: false, username: 'scanner', hasPassword: false },
    }),
  )
}
