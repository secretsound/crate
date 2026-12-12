import type { IncomingMessage, ServerResponse } from 'node:http'
import type {
  BackupConfig,
  BackupConfigWrite,
  BackupHealth,
  BackupRun,
  IntegrityRun,
  LogEntry,
  SidecarState,
  SystemConfig,
  SystemConfigWrite,
  UpdateStatus,
} from '../src/api/reliability'
import { db, liveDocs, onResetDb } from './db'

type Handler = (req: Request, url: URL, params: string[]) => Response | Promise<Response>
type Route = (method: string, path: string, handler: Handler, isPublic?: boolean) => void

interface Deps {
  json: (data: unknown, status?: number) => Response
  bad: (message: string) => Error
  notFound: (what?: string) => Error
  noContent: () => Response
}

const HOUR = 3_600_000
const DAY = 24 * HOUR
const ago = (ms: number) => new Date(Date.now() - ms).toISOString()
const ahead = (ms: number) => new Date(Date.now() + ms).toISOString()

function initialConfig(): SystemConfig {
  return {
    sidecars: { enabled: true },
    scrub: { enabled: true, schedule: 'weekly', rateMbps: 0 },
    metrics: { enabled: false, tokenSet: false },
    updates: { enabled: false },
    proxy: {
      trustedProxies: [],
      forwardAuth: { enabled: false, userHeader: 'Remote-User', emailHeader: 'Remote-Email', groupsHeader: 'Remote-Groups', autoProvision: false, adminGroup: '' },
    },
    detected: { remoteAddr: '127.0.0.1:51734', client: '127.0.0.1', trusted: false, https: false, host: 'localhost:8094' },
  }
}

function initialBackupConfig(): BackupConfig {
  return {
    enabled: true,
    schedule: 'daily',
    keep: 14,
    compression: 'zstd',
    includes: { originals: true, archives: true, thumbnails: false },
    target: { kind: 'local', dir: '/data/backups' },
    hasPassphrase: true,
    hasSecretKey: false,
    hasPassword: false,
    hasKey: false,
  }
}

const run = (n: number, hoursAgo: number, over: Partial<BackupRun> = {}): BackupRun => ({
  id: `bk_${n}`,
  startedAt: ago(hoursAgo * HOUR),
  finishedAt: ago(hoursAgo * HOUR - 41_000),
  status: 'ok',
  triggeredBy: 'schedule',
  name: `crate-20260101-0300${n}.crbk`,
  target: 'Folder /data/backups',
  sizeBytes: 214_000_000 - n * 1_300_000,
  documents: 1_240 - n * 3,
  includes: { originals: true, archives: true, thumbnails: false },
  available: true,
  verifiedAt: n === 1 ? ago(2 * HOUR) : null,
  ...over,
})

let config = initialConfig()
let backupConfig = initialBackupConfig()
let backups: BackupRun[] = []
let integrity: IntegrityRun[] = []
let sidecars: SidecarState
let updates: UpdateStatus
let counter = 0

function reset() {
  config = initialConfig()
  backupConfig = initialBackupConfig()
  backups = [run(1, 5), run(2, 29), run(3, 53), run(4, 77, { status: 'failed', sizeBytes: 0, documents: 0, error: 'write /data/backups: no space left on device', available: false })]
  integrity = [
    {
      id: 'int_1',
      startedAt: ago(2 * DAY),
      finishedAt: ago(2 * DAY - 190_000),
      status: 'ok',
      triggeredBy: 'schedule',
      filesChecked: 2_480,
      bytesChecked: 1_960_000_000,
      problemCount: 0,
      problems: [],
    },
  ]
  sidecars = {
    enabled: true,
    root: '/data/export-mirror',
    files: 0,
    lastWritten: ago(3 * HOUR),
    running: false,
    lastRebuild: { written: 0, unchanged: 0, removed: 0, failed: 0, at: ago(DAY) },
  }
  updates = {
    available: true,
    enabled: false,
    source: 'github.com/crate-docs/crate',
    current: '1.4.0',
    updateAvailable: false,
    notice: false,
  }
  counter = 0
}
reset()
onResetDb.push(reset)

const healthOf = (): BackupHealth => {
  const ok = backups.find((b) => b.status === 'ok')
  const fail = backups.find((b) => b.status === 'failed')
  const never = !ok
  const overdue = !!backupConfig.enabled && (never || Date.now() - Date.parse(ok.startedAt) > 2 * DAY)
  return {
    enabled: backupConfig.enabled,
    schedule: backupConfig.schedule,
    lastSuccess: ok?.startedAt ?? null,
    lastFailure: fail && (!ok || Date.parse(fail.startedAt) > Date.parse(ok.startedAt)) ? fail.startedAt : undefined,
    never,
    overdue,
    next: backupConfig.enabled ? ahead(19 * HOUR) : null,
    running: false,
  }
}

export function registerReliabilityRoutes(route: Route, { json, bad, notFound }: Deps): void {
  const countFiles = () => liveDocs().length

  route('GET', '/system/config', () => json(config))
  route('PUT', '/system/config', async (req) => {
    const body = (await req.json()) as SystemConfigWrite
    for (const cidr of body.proxy.trustedProxies) {
      if (!/^[0-9a-fA-F:.]+(\/\d{1,3})?$/.test(cidr)) throw bad(`“${cidr}” is not an IP address or CIDR range`)
    }
    config = {
      ...config,
      sidecars: body.sidecars,
      scrub: body.scrub,
      updates: body.updates,
      proxy: body.proxy,
      metrics: {
        enabled: body.metrics.enabled,
        tokenSet: body.metrics.clearToken ? false : body.metrics.token ? true : config.metrics.tokenSet,
      },
    }
    updates = { ...updates, enabled: config.updates.enabled }
    return json(config)
  })

  route('GET', '/system/resources', () => {
    const docs = countFiles()
    return json({
      resources: {
        goroutines: 38,
        heapBytes: 41_000_000,
        sysBytes: 78_000_000,
        gcCycles: 112,
        hasProcess: true,
        rssBytes: 96_000_000 + Math.round(Math.random() * 2_000_000),
        cpuSeconds: 412,
        cpuPercent: 1.4 + Math.random(),
        openFds: 42,
        startedAt: Math.floor(Date.now() / 1000) - 3 * 86_400,
        numCpu: 4,
        hasHost: true,
        memTotalBytes: 4_000_000_000,
        memAvailableBytes: 2_100_000_000,
        load1: 0.31,
        hasCgroup: false,
        cgroupLimitBytes: 0,
      },
      documents: docs,
      storageBytes: docs * 1_650_000,
      databaseBytes: 14_300_000,
      jobs: {
        pending: liveDocs().filter((d) => d.status === 'pending').length,
        running: liveDocs().filter((d) => d.status === 'processing').length,
        failed: liveDocs().filter((d) => d.status === 'failed').length,
      },
      disk: { known: true, freeBytes: 182_000_000_000, totalBytes: 500_000_000_000 },
      lowResource: false,
      workers: 2,
      heavyTaskSlots: 2,
    })
  })

  route('GET', '/system/health', () => {
    const latest = integrity[0]
    return json({
      backup: healthOf(),
      integrity: latest && { status: latest.status, problemCount: latest.problemCount, finishedAt: latest.finishedAt, filesChecked: latest.filesChecked, id: latest.id },
      update: { available: updates.available && updates.enabled, notice: updates.notice, latest: updates.latest ?? '', url: updates.url ?? '' },
    })
  })

  // ---- integrity
  route('GET', '/system/integrity', () => json({ latest: integrity[0] ?? null, history: integrity, next: config.scrub.enabled ? ahead(5 * DAY) : null, progress: { running: false, checked: 0, total: 0 } }))
  route('GET', '/system/integrity/:id', (_r, _u, [id]) => {
    const r = integrity.find((x) => x.id === id)
    if (!r) throw notFound('integrity run')
    return json(r)
  })
  route('POST', '/system/integrity/run', () => {
    const docs = liveDocs()
    const files = docs.length
    integrity.unshift({
      id: `int_${++counter + 1}`,
      startedAt: new Date().toISOString(),
      finishedAt: new Date().toISOString(),
      status: 'ok',
      triggeredBy: 'manual',
      filesChecked: files,
      bytesChecked: files * 1_650_000,
      problemCount: 0,
      problems: [],
    })
    return json({ progress: { running: false, checked: files, total: files } }, 202)
  })

  // ---- sidecars
  route('GET', '/system/sidecars', () => json({ ...sidecars, enabled: config.sidecars.enabled, files: config.sidecars.enabled ? countFiles() : 0 }))
  route('POST', '/system/sidecars/rebuild', () => {
    const n = countFiles()
    sidecars = { ...sidecars, files: n, lastWritten: new Date().toISOString(), lastRebuild: { written: n, unchanged: 0, removed: 0, failed: 0, at: new Date().toISOString() } }
    return json({ ...sidecars, enabled: config.sidecars.enabled })
  })

  // ---- updates
  route('GET', '/system/updates', () => json(updates))
  route('POST', '/system/updates/check', () => {
    updates = { ...updates, checkedAt: new Date().toISOString() }
    if (updates.enabled) {
      updates = { ...updates, latest: '1.5.0', url: 'https://github.com/crate-docs/crate/releases/tag/v1.5.0', name: 'Crate 1.5.0', updateAvailable: true, notice: updates.dismissed !== '1.5.0' }
    }
    return json(updates)
  })
  route('POST', '/system/updates/dismiss', () => {
    updates = { ...updates, notice: false, dismissed: updates.latest }
    return json(updates)
  })

  // ---- backups
  route('GET', '/backups/config', () => json(backupConfig))
  route('PUT', '/backups/config', async (req) => {
    const body = (await req.json()) as BackupConfigWrite
    if (body.keep < 1) throw bad('keep at least one backup')
    if (body.enabled && !backupConfig.hasPassphrase && !body.passphrase) throw bad('a passphrase is required')
    backupConfig = {
      ...backupConfig,
      enabled: body.enabled,
      schedule: body.schedule,
      keep: body.keep,
      compression: body.compression,
      includes: body.includes,
      target: body.target,
      hasPassphrase: backupConfig.hasPassphrase || !!body.passphrase,
      hasSecretKey: backupConfig.hasSecretKey || !!body.s3Secret,
      hasPassword: backupConfig.hasPassword || !!body.sftpPassword,
      hasKey: backupConfig.hasKey || !!body.sftpKey,
    }
    return json(backupConfig)
  })
  route('GET', '/backups', () => json({ items: backups, health: healthOf(), running: false }))
  route('POST', '/backups/run', () => {
    backups.unshift(run(++counter + 10, 0.01, { triggeredBy: 'manual', name: `crate-${Date.now()}.crbk` }))
    return json({ running: false }, 202)
  })
  route('POST', '/backups/test-target', () => json({ ok: true }))
  route('GET', '/backups/remotes', () => json({ items: [{ id: 'cl_1', name: 'Family Drive', provider: 'drive', path: '/', connected: true }] }))
  route('POST', '/backups/:id/verify', (_r, _u, [id]) => {
    const r = backups.find((b) => b.id === id)
    if (!r) throw notFound('backup')
    r.verifiedAt = new Date().toISOString()
    return json({
      ok: true,
      run: r,
      contents: { createdAt: r.startedAt, version: '1.4.0', dialect: 'sqlite', documents: r.documents, files: r.documents * 2, bytes: r.sizeBytes * 2, missing: 0, secretKey: true },
    })
  })
  route('GET', '/backups/:id/download', () => new Response('mock backup', { headers: { 'Content-Type': 'application/octet-stream' } }))

  // ---- restore (setup wizard); the passphrase "wrong" fails so the error path can be tried
  route(
    'POST',
    '/setup/restore',
    async (req) => {
      if (!db.needsSetup) throw bad('this instance is already set up')
      const form = await req.formData()
      const file = form.get('file')
      const pass = String(form.get('passphrase') ?? '')
      if (!(file instanceof Blob) || !pass) throw bad('a backup file and passphrase are required')
      if (pass === 'wrong') throw bad('wrong passphrase, or the file is not a Crate backup')
      db.needsSetup = false
      return json({ ok: true, documents: 1240, createdAt: ago(DAY), version: '1.4.0' })
    },
    true,
  )

  // ---- logs
  route('GET', '/logs', (_r, url) => {
    const level = (url.searchParams.get('level') ?? 'info').toUpperCase()
    const q = (url.searchParams.get('q') ?? '').toLowerCase()
    const rank: Record<string, number> = { DEBUG: 0, INFO: 1, WARN: 2, ERROR: 3 }
    const entries = seedLogs().filter((e) => rank[e.level]! >= (rank[level] ?? 1) && (!q || `${e.msg} ${e.attrs ?? ''}`.toLowerCase().includes(q)))
    return json({ entries, capacity: 5000 })
  })
  route('GET', '/logs/download', () => new Response(seedLogs().map((e) => `${e.time} ${e.level} ${e.msg} ${e.attrs ?? ''}`).join('\n'), { headers: { 'Content-Type': 'text/plain' } }))
  void db
}

function seedLogs(): LogEntry[] {
  const base = Date.now() - 12 * 60_000
  const rows: [string, string, string?][] = [
    ['INFO', 'crate starting', 'version=1.4.0 addr=:8080'],
    ['INFO', 'database opened', 'driver=sqlite migrations=ok'],
    ['DEBUG', 'ocr worker ready', 'languages=eng+deu'],
    ['INFO', 'http server listening', 'addr=:8080'],
    ['INFO', 'job done', 'stage=ocr doc=doc_14 took=1.2s'],
    ['INFO', 'job done', 'stage=thumbnail doc=doc_14 took=210ms'],
    ['WARN', 'email poll slow', 'account=Family took=9.4s'],
    ['INFO', 'backup finished', 'size=214MB documents=1240 took=41s'],
    ['ERROR', 'cloud sync failed', 'source=Family Drive err="token expired"'],
    ['INFO', 'integrity check finished', 'files=2480 problems=0'],
    ['INFO', 'job done', 'stage=classify doc=doc_15 took=64ms'],
    ['WARN', 'slow query', 'query=search took=612ms'],
  ]
  return rows.map(([level, msg, attrs], i) => ({ seq: i + 1, time: new Date(base + i * 55_000).toISOString(), level: level!, msg: msg!, attrs }))
}

/** Streams a heartbeat log line every few seconds so "follow" has something to show. */
export function handleLogStream(req: IncomingMessage, res: ServerResponse): void {
  res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache', Connection: 'keep-alive', 'X-Accel-Buffering': 'no' })
  res.flushHeaders()
  res.write('retry: 3000\n: connected\n\n')
  let seq = 1_000 + Math.floor(Date.now() / 1000)
  const tick = setInterval(() => {
    const e: LogEntry = { seq: ++seq, time: new Date().toISOString(), level: 'INFO', msg: 'job done', attrs: `stage=ocr doc=doc_${seq % 90} took=${(Math.random() * 2).toFixed(1)}s` }
    res.write(`event: log\ndata: ${JSON.stringify(e)}\n\n`)
  }, 4_000)
  req.on('close', () => clearInterval(tick))
}
