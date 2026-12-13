import { db, onResetDb } from './db'

type Handler = (req: Request, url: URL, params: string[]) => Response | Promise<Response>
type Route = (method: string, path: string, handler: Handler, isPublic?: boolean) => void

interface Helpers {
  json: (data: unknown, status?: number) => Response
  bad: (message: string) => Error
  forbidden: (message?: string) => Error
  noContent: () => Response
}

const presets = [
  { id: 'gmail', name: 'Gmail', host: 'imap.gmail.com', port: 993, security: 'tls', help: 'Use an app password if 2-step verification is on.' },
  { id: 'outlook', name: 'Outlook', host: 'outlook.office365.com', port: 993, security: 'tls', help: 'Works with Outlook.com and Microsoft 365.' },
  { id: 'icloud', name: 'iCloud Mail', host: 'imap.mail.me.com', port: 993, security: 'tls', help: 'Mail only. iCloud Drive is not supported.' },
  { id: 'fastmail', name: 'Fastmail', host: 'imap.fastmail.com', port: 993, security: 'tls', help: 'Plus addressing can map to tags.' },
  { id: 'yahoo', name: 'Yahoo Mail', host: 'imap.mail.yahoo.com', port: 993, security: 'tls', help: 'Yahoo requires an app password.' },
  { id: 'custom', name: 'Other IMAP server', host: '', port: 993, security: 'tls', help: 'Any provider that speaks IMAP.' },
]

const providers = [
  { id: 'drive', name: 'Google Drive', backend: 'drive', oauth: true, builtinClient: false, fields: [] },
  { id: 'onedrive', name: 'OneDrive', backend: 'onedrive', oauth: true, builtinClient: true, fields: [] },
  { id: 'dropbox', name: 'Dropbox', backend: 'dropbox', oauth: true, builtinClient: true, fields: [] },
  { id: 'box', name: 'Box', backend: 'box', oauth: true, builtinClient: true, fields: [] },
  { id: 'pcloud', name: 'pCloud', backend: 'pcloud', oauth: true, builtinClient: true, fields: [] },
  {
    id: 'webdav', name: 'Nextcloud / WebDAV', backend: 'webdav', oauth: false, builtinClient: false,
    fields: [
      { key: 'url', label: 'Server URL', type: 'text', required: true, secret: false, help: 'Nextcloud: https://cloud.example.com/remote.php/dav/files/USERNAME/' },
      { key: 'vendor', label: 'Server type', type: 'select', required: false, secret: false, default: 'nextcloud', options: ['nextcloud', 'owncloud', 'sharepoint', 'other'] },
      { key: 'user', label: 'Username', type: 'text', required: false, secret: false },
      { key: 'pass', label: 'Password or app password', type: 'password', required: false, secret: true },
    ],
  },
  {
    id: 's3', name: 'S3-compatible storage', backend: 's3', oauth: false, builtinClient: false,
    fields: [
      { key: 'provider', label: 'Provider', type: 'select', required: false, secret: false, default: 'AWS', options: ['AWS', 'Minio', 'Cloudflare', 'Backblaze', 'Wasabi', 'DigitalOcean', 'Other'] },
      { key: 'access_key_id', label: 'Access key ID', type: 'text', required: true, secret: false },
      { key: 'secret_access_key', label: 'Secret access key', type: 'password', required: true, secret: true },
      { key: 'region', label: 'Region', type: 'text', required: false, secret: false },
      { key: 'endpoint', label: 'Endpoint', type: 'text', required: false, secret: false, help: 'Leave empty for AWS' },
    ],
  },
  {
    id: 'sftp', name: 'SFTP', backend: 'sftp', oauth: false, builtinClient: false,
    fields: [
      { key: 'host', label: 'Host', type: 'text', required: true, secret: false },
      { key: 'port', label: 'Port', type: 'number', required: false, secret: false, default: '22' },
      { key: 'user', label: 'Username', type: 'text', required: true, secret: false },
      { key: 'pass', label: 'Password', type: 'password', required: false, secret: true },
      { key: 'key_pem', label: 'Private key (PEM)', type: 'textarea', required: false, secret: true },
    ],
  },
  { id: 'local', name: 'Folder on the server', backend: 'local', oauth: false, builtinClient: false, fields: [] },
]

interface Account {
  id: string
  name: string
  enabled: boolean
  hasPassword: boolean
  host: string
  port: number
  security: string
  username: string
  authType: string
  pollMinutes: number
  preset: string
  rules: { name: string; folder: string; consume: string; enabled: boolean }[]
  createdAt: string
  updatedAt: string
}

interface Cloud {
  id: string
  name: string
  provider: string
  enabled: boolean
  connected: boolean
  remotePath: string
  mode: string
  intervalMinutes: number
  createdAt: string
  updatedAt: string
}

interface RequestLink {
  id: string
  token: string
  title: string
  message: string
  folderId: string | null
  tagIds: string[]
  hasPassword: boolean
  password: string
  expiresAt: string | null
  maxFiles: number
  maxFileMb: number
  enabled: boolean
  uploadCount: number
  createdAt: string
  updatedAt: string
}

function demoLink(): RequestLink {
  return {
    id: 'req_demo',
    token: 'demo-upload',
    title: 'Tax documents',
    message: 'Please send the 2026 return.',
    folderId: null,
    tagIds: [],
    hasPassword: false,
    password: '',
    expiresAt: null,
    maxFiles: 20,
    maxFileMb: 32,
    enabled: true,
    uploadCount: 2,
    createdAt: '2026-12-01T15:00:00.000Z',
    updatedAt: '2026-12-01T15:00:00.000Z',
  }
}

const accounts: Account[] = []
const clouds: Cloud[] = []
const links: RequestLink[] = [demoLink()]

interface FolderRow {
  id: string
  name: string
  path: string
  enabled: boolean
  builtin: boolean
  pathLocked: boolean
  pollSeconds: number
  subdirsAsFolders: boolean
  postAction: 'keep' | 'move' | 'delete'
  pattern: string
  minAgeSeconds: number
  folderId: string | null
  documentTypeId: string | null
  tagIds: string[]
  entityIds: string[]
  ownerId: string | null
  spaceId: string | null
  createdAt: string
  updatedAt: string
  lastRun: { id: string; sourceType: string; sourceId: string; status: string; imported: number; skipped: number; failed: number; message: string; startedAt: string; finishedAt: string } | null
  totalImported: number
  running: boolean
}

function consumeFolder(): FolderRow {
  const ts = '2026-01-01T00:00:00.000Z'
  return {
    id: 'consume', name: 'Consume folder', path: '/data/consume', enabled: true, builtin: true, pathLocked: true,
    pollSeconds: 5, subdirsAsFolders: false, postAction: 'delete', pattern: '', minAgeSeconds: 0,
    folderId: null, documentTypeId: null, tagIds: [], entityIds: [], ownerId: null, spaceId: null,
    createdAt: ts, updatedAt: ts, lastRun: null, totalImported: 0, running: false,
  }
}

const folderRows: FolderRow[] = []
function resetFolders() {
  folderRows.splice(0, folderRows.length, consumeFolder())
}
resetFolders()
const edge = { username: 'scanner', hasPassword: false, ftpEnabled: false, ftpPort: 2121, ftpPublicHost: '', barcodesEnabled: true }

onResetDb.push(() => {
  accounts.splice(0)
  clouds.splice(0)
  links.splice(0, links.length, demoLink())
  Object.assign(edge, { username: 'scanner', hasPassword: false, ftpEnabled: false, ftpPort: 2121, ftpPublicHost: '', barcodesEnabled: true })
  resetFolders()
})

function id() {
  return Math.random().toString(36).slice(2, 10)
}

function now() {
  return new Date().toISOString()
}

function admin(h: Helpers) {
  if (db.session?.role !== 'admin') throw h.forbidden()
}

function status() {
  return {
    oauthCallbackPath: '/api/v1/sources/oauth/callback',
    email: { accounts: accounts.length, enabled: accounts.filter((a) => a.enabled).length },
    cloud: { sources: clouds.length, connected: clouds.filter((c) => c.connected).length },
    webdav: { path: '/dav/inbox', scannerReady: edge.hasPassword, username: edge.username },
    ftp: { enabled: edge.ftpEnabled, port: edge.ftpPort, publicHost: edge.ftpPublicHost, listening: edge.ftpEnabled, username: edge.username, hasPassword: edge.hasPassword },
    fileRequests: { active: links.filter((l) => l.enabled).length },
    barcodes: { enabled: edge.barcodesEnabled, rasterAvailable: true },
    runs: [],
  }
}

function linkView(req: Request, link: RequestLink) {
  const url = new URL(req.url)
  return { ...link, password: undefined, url: `${url.origin}/u/${link.token}` }
}

const PNG = Uint8Array.from(atob('iVBORw0KGgoAAAANSUhEUgAAAAoAAAAKCAYAAACNMs+9AAAAFUlEQVQYV2P8z8BQz0AEYBxVSF+FABJADveWkH6oAAAAAElFTkSuQmCC'), (c) => c.charCodeAt(0))

export function registerSourceRoutes(route: Route, h: Helpers) {
  route('GET', '/sources/status', () => h.json(status()))
  route('PATCH', '/sources/settings', async (req) => {
    admin(h)
    const body = (await req.json()) as Record<string, unknown>
    if (typeof body.scannerUsername === 'string' && body.scannerUsername.trim()) edge.username = body.scannerUsername.trim()
    if (typeof body.scannerPassword === 'string' && body.scannerPassword) edge.hasPassword = true
    if (typeof body.ftpEnabled === 'boolean') edge.ftpEnabled = body.ftpEnabled
    if (typeof body.ftpPort === 'number') edge.ftpPort = body.ftpPort
    if (typeof body.ftpPublicHost === 'string') edge.ftpPublicHost = body.ftpPublicHost
    if (typeof body.barcodesEnabled === 'boolean') edge.barcodesEnabled = body.barcodesEnabled
    return h.json(status())
  })

  route('GET', '/sources/email/presets', () => {
    admin(h)
    return h.json({ items: presets })
  })
  route('GET', '/sources/email/accounts', () => {
    admin(h)
    return h.json({ items: accounts })
  })
  route('POST', '/sources/email/accounts', async (req) => {
    admin(h)
    const body = (await req.json()) as Partial<Account> & { password?: string; rules?: Account['rules'] }
    if (!body.host || !body.username) throw h.bad('host and username are required')
    const account: Account = {
      id: id(),
      name: String(body.name || 'Mailbox'),
      enabled: body.enabled !== false,
      hasPassword: !!body.password,
      host: String(body.host),
      port: Number(body.port || 993),
      security: String(body.security || 'tls'),
      username: String(body.username),
      authType: 'password',
      pollMinutes: 10,
      preset: String(body.preset || 'custom'),
      rules: body.rules ?? [],
      createdAt: now(),
      updatedAt: now(),
    }
    accounts.unshift(account)
    return h.json(account, 201)
  })
  route('PATCH', '/sources/email/accounts/:id', async (req, _url, params) => {
    admin(h)
    const account = accounts.find((a) => a.id === params[0])
    if (!account) throw h.bad('email account not found')
    const body = (await req.json()) as Partial<Account>
    Object.assign(account, { name: body.name ?? account.name, enabled: body.enabled ?? account.enabled, host: body.host ?? account.host, port: body.port ?? account.port, username: body.username ?? account.username, updatedAt: now() })
    return h.json(account)
  })
  route('DELETE', '/sources/email/accounts/:id', (_req, _url, params) => {
    admin(h)
    const i = accounts.findIndex((a) => a.id === params[0])
    if (i >= 0) accounts.splice(i, 1)
    return h.noContent()
  })
  route('POST', '/sources/email/accounts/:id/run', () => {
    admin(h)
    return h.json({ id: id(), sourceType: 'email', sourceId: '', status: 'ok', imported: 0, skipped: 0, failed: 0, message: '', startedAt: now(), finishedAt: now() })
  })

  route('GET', '/sources/cloud/providers', () => {
    admin(h)
    return h.json({ items: providers })
  })
  route('GET', '/sources/cloud', () => {
    admin(h)
    return h.json({ items: clouds })
  })
  route('POST', '/sources/cloud', async (req) => {
    admin(h)
    const body = (await req.json()) as Partial<Cloud>
    if (!body.provider) throw h.bad('unknown provider')
    const src: Cloud = {
      id: id(),
      name: String(body.name || body.provider),
      provider: String(body.provider),
      enabled: body.enabled !== false,
      connected: body.provider === 'local',
      remotePath: String(body.remotePath || ''),
      mode: 'watch',
      intervalMinutes: 15,
      createdAt: now(),
      updatedAt: now(),
    }
    clouds.unshift(src)
    return h.json(src, 201)
  })
  route('PATCH', '/sources/cloud/:id', async (req, _url, params) => {
    admin(h)
    const src = clouds.find((c) => c.id === params[0])
    if (!src) throw h.bad('cloud source not found')
    const body = (await req.json()) as Partial<Cloud>
    Object.assign(src, { name: body.name ?? src.name, enabled: body.enabled ?? src.enabled, remotePath: body.remotePath ?? src.remotePath, updatedAt: now() })
    return h.json(src)
  })
  route('DELETE', '/sources/cloud/:id', (_req, _url, params) => {
    admin(h)
    const i = clouds.findIndex((c) => c.id === params[0])
    if (i >= 0) clouds.splice(i, 1)
    return h.noContent()
  })
  route('POST', '/sources/cloud/:id/oauth/start', (_req, _url, params) => {
    admin(h)
    return h.json({ authUrl: 'https://example.invalid/oauth', state: params[0], flow: 'redirect', redirectUrl: '/api/v1/sources/oauth/callback' })
  })
  route('POST', '/sources/cloud/:id/oauth/complete', (_req, _url, params) => {
    admin(h)
    const src = clouds.find((c) => c.id === params[0])
    if (!src) throw h.bad('cloud source not found')
    src.connected = true
    return h.json(src)
  })
  route('POST', '/sources/cloud/:id/run', (_req, _url, params) => {
    admin(h)
    return h.json({ id: id(), sourceType: 'cloud', sourceId: params[0], status: 'ok', imported: 0, skipped: 0, failed: 0, message: '', startedAt: now(), finishedAt: now() })
  })
  route('POST', '/sources/takeout', () => {
    admin(h)
    return h.json({ id: id(), sourceType: 'cloud', sourceId: 'takeout', status: 'running', imported: 0, skipped: 0, failed: 0, message: '', startedAt: now() }, 202)
  })
  route('GET', '/sources/remotes', () => {
    admin(h)
    return h.json({ items: clouds.map((c) => ({ id: c.id, name: c.name, provider: c.provider, path: c.remotePath, connected: c.connected })) })
  })
  route('GET', '/sources/oauth/callback', () => new Response('<!doctype html><title>Crate</title><p>Connected. You can close this window.</p>', { headers: { 'Content-Type': 'text/html' } }), true)

  route('GET', '/file-requests', (req) => {
    admin(h)
    return h.json({ items: links.map((link) => linkView(req, link)) })
  })
  route('POST', '/file-requests', async (req) => {
    admin(h)
    const body = (await req.json()) as Partial<RequestLink> & { password?: string }
    if (!body.title) throw h.bad('title is required')
    const link: RequestLink = {
      id: id(),
      token: id() + id(),
      title: String(body.title),
      message: String(body.message || ''),
      folderId: null,
      tagIds: [],
      hasPassword: !!body.password,
      password: String(body.password || ''),
      expiresAt: body.expiresAt ?? null,
      maxFiles: Number(body.maxFiles || 0),
      maxFileMb: Number(body.maxFileMb || 32),
      enabled: body.enabled !== false,
      uploadCount: 0,
      createdAt: now(),
      updatedAt: now(),
    }
    links.unshift(link)
    return h.json(linkView(req, link), 201)
  })
  route('PATCH', '/file-requests/:id', async (req, _url, params) => {
    admin(h)
    const link = links.find((l) => l.id === params[0])
    if (!link) throw h.bad('file request not found')
    const body = (await req.json()) as Partial<RequestLink>
    Object.assign(link, { title: body.title ?? link.title, message: body.message ?? link.message, enabled: body.enabled ?? link.enabled, maxFiles: body.maxFiles ?? link.maxFiles, updatedAt: now() })
    return h.json(linkView(req, link))
  })
  route('DELETE', '/file-requests/:id', (_req, _url, params) => {
    admin(h)
    const i = links.findIndex((l) => l.id === params[0])
    if (i >= 0) links.splice(i, 1)
    return h.noContent()
  })
  route('GET', '/file-requests/:id/qr', () => new Response(PNG, { headers: { 'Content-Type': 'image/png' } }))
  route('GET', '/file-requests/public/:token', (_req, _url, params) => {
    const link = links.find((l) => l.token === params[0])
    if (!link) throw h.bad('not found')
    const full = link.maxFiles > 0 && link.uploadCount >= link.maxFiles
    return h.json({
      title: link.title,
      message: link.message,
      requiresPassword: link.hasPassword,
      expired: false,
      closed: !link.enabled || full,
      maxFileMb: link.maxFileMb || 32,
      remaining: link.maxFiles > 0 ? Math.max(0, link.maxFiles - link.uploadCount) : null,
    })
  }, true)
  route('POST', '/file-requests/public/:token', async (req, _url, params) => {
    const link = links.find((l) => l.token === params[0])
    if (!link || !link.enabled) return h.json({ error: { code: 'closed', message: 'this upload link is closed' } }, 403)
    if (link.hasPassword) {
      const form = await req.formData()
      if (String(form.get('password') || '') !== link.password) return h.json({ error: { code: 'password', message: 'password is incorrect' } }, 403)
    }
    link.uploadCount += 1
    return h.json({ id: id(), title: 'upload', source: 'filerequest', sourceDetail: link.title, originalFilename: 'upload.bin', mimeType: 'application/octet-stream', size: 1, status: 'pending' }, 201)
  }, true)

  const mountHint = 'Mount the host folder into the container, then add the path inside the container. For example: podman run -v /mnt/nas/scans:/mnt/scans:Z (docker accepts the same -v flag). Then add /mnt/scans as a source.'
  const checkFolderPath = (raw: string) => {
    const path = raw.trim().replace(/\/+$/, '') || '/'
    if (!path.startsWith('/')) throw h.bad('path must be absolute, like /mnt/scans')
    if (path === '/data') throw h.bad("that path is Crate's own data directory")
    if (/\/(originals|archive|thumbnails|backups)(\/|$)/.test(path)) {
      throw h.bad("that path is inside Crate's own storage (originals, archive, thumbnails or backups)")
    }
    if (path.includes('missing')) throw h.bad(`no such directory. ${mountHint}`)
    if (path.includes('denied')) throw h.bad(`permission denied. ${mountHint}`)
    return path
  }

  route('GET', '/sources/folders', () => {
    admin(h)
    return h.json({ items: folderRows })
  })
  route('POST', '/sources/folders/check', async (req) => {
    admin(h)
    const body = (await req.json()) as { path?: string }
    const path = checkFolderPath(String(body.path ?? ''))
    return h.json({ ok: true, path })
  })
  route('POST', '/sources/folders', async (req) => {
    admin(h)
    const body = (await req.json()) as Partial<FolderRow>
    const path = checkFolderPath(String(body.path ?? ''))
    if (folderRows.some((f) => f.path === path)) throw h.bad('a source already watches that folder')
    const row: FolderRow = {
      ...consumeFolder(),
      id: id(), name: String(body.name || 'Folder').trim(), path, enabled: body.enabled !== false, builtin: false, pathLocked: false,
      pollSeconds: body.pollSeconds || 5, subdirsAsFolders: !!body.subdirsAsFolders,
      postAction: body.postAction === 'keep' || body.postAction === 'delete' ? body.postAction : 'move',
      pattern: body.pattern ?? '', minAgeSeconds: body.minAgeSeconds ?? 5,
      folderId: body.folderId ?? null, documentTypeId: body.documentTypeId ?? null,
      tagIds: body.tagIds ?? [], entityIds: body.entityIds ?? [],
      ownerId: body.ownerId ?? db.session?.id ?? null, spaceId: body.spaceId ?? null,
      createdAt: now(), updatedAt: now(), lastRun: null, totalImported: 0,
    }
    folderRows.push(row)
    return h.json(row, 201)
  })
  route('PATCH', '/sources/folders/:id', async (req, _url, params) => {
    admin(h)
    const row = folderRows.find((f) => f.id === params[0])
    if (!row) throw h.bad('folder not found')
    const body = (await req.json()) as Partial<FolderRow>
    if (typeof body.path === 'string' && row.builtin && body.path.replace(/\/+$/, '') !== row.path) {
      throw h.bad('the consume folder path is set by CRATE_CONSUME_DIR')
    }
    if (typeof body.name === 'string' && body.name.trim()) row.name = body.name.trim()
    if (typeof body.enabled === 'boolean') row.enabled = body.enabled
    if (!row.builtin && typeof body.path === 'string') row.path = checkFolderPath(body.path)
    if (typeof body.pollSeconds === 'number') row.pollSeconds = body.pollSeconds
    if (typeof body.subdirsAsFolders === 'boolean') row.subdirsAsFolders = body.subdirsAsFolders
    if (body.postAction === 'keep' || body.postAction === 'move' || body.postAction === 'delete') row.postAction = body.postAction
    if (typeof body.pattern === 'string') row.pattern = body.pattern
    if (typeof body.minAgeSeconds === 'number') row.minAgeSeconds = body.minAgeSeconds
    row.updatedAt = now()
    return h.json(row)
  })
  route('DELETE', '/sources/folders/:id', (_req, _url, params) => {
    admin(h)
    const row = folderRows.find((f) => f.id === params[0])
    if (!row) throw h.bad('folder not found')
    if (row.builtin) throw h.bad('the consume folder is built in and cannot be removed')
    folderRows.splice(folderRows.indexOf(row), 1)
    return h.noContent()
  })
  route('POST', '/sources/folders/:id/run', (_req, _url, params) => {
    admin(h)
    const row = folderRows.find((f) => f.id === params[0])
    if (!row) throw h.bad('folder not found')
    const run = {
      id: id(), sourceType: 'folder', sourceId: row.id, status: 'ok', imported: 1, skipped: 0, failed: 0, message: '',
      startedAt: now(), finishedAt: now(),
    }
    row.lastRun = run
    row.totalImported += 1
    return h.json(run)
  })
}
