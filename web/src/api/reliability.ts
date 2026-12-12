import { apiUrl, http, parseError, baseHeaders } from './client'
import type { ID, Items } from './types'

const enc = encodeURIComponent

// ---- system configuration -----------------------------------------------------------

export interface ForwardAuthConfig {
  enabled: boolean
  userHeader: string
  emailHeader: string
  groupsHeader: string
  autoProvision: boolean
  adminGroup: string
}

export interface SystemConfig {
  sidecars: { enabled: boolean }
  scrub: { enabled: boolean; schedule: string; rateMbps: number }
  metrics: { enabled: boolean; tokenSet: boolean }
  updates: { enabled: boolean }
  proxy: { trustedProxies: string[]; forwardAuth: ForwardAuthConfig }
  /** How this very request reached Crate, so admins can check the proxy settings. */
  detected: { remoteAddr: string; client: string; trusted: boolean; https: boolean; host: string }
  acmeDomain?: string
}

export interface SystemConfigWrite {
  sidecars: { enabled: boolean }
  scrub: { enabled: boolean; schedule: string; rateMbps: number }
  metrics: { enabled: boolean; token?: string; clearToken?: boolean }
  updates: { enabled: boolean }
  proxy: { trustedProxies: string[]; forwardAuth: ForwardAuthConfig }
}

export interface ResourceSample {
  goroutines: number
  heapBytes: number
  sysBytes: number
  gcCycles: number
  hasProcess: boolean
  rssBytes: number
  cpuSeconds: number
  cpuPercent: number
  openFds: number
  startedAt: number
  numCpu: number
  hasHost: boolean
  memTotalBytes: number
  memAvailableBytes: number
  load1: number
  hasCgroup: boolean
  cgroupLimitBytes: number
}

export interface SystemResources {
  resources: ResourceSample
  documents: number
  storageBytes: number
  databaseBytes: number
  jobs: { pending: number; running: number; failed: number }
  disk: { known: boolean; freeBytes?: number; totalBytes?: number }
  lowResource: boolean
  workers: number
  heavyTaskSlots: number
}

// ---- integrity ----------------------------------------------------------------------------

export interface IntegrityProblem {
  kind: 'missing' | 'corrupt' | 'unreadable' | string
  file: string
  key: string
  documentId: ID
  title: string
  detail?: string
}

export interface IntegrityRun {
  id: ID
  startedAt: string
  finishedAt: string | null
  status: 'running' | 'ok' | 'failed' | 'error'
  triggeredBy: string
  filesChecked: number
  bytesChecked: number
  problemCount: number
  problems: IntegrityProblem[]
  error?: string
}

export interface IntegrityState {
  latest: IntegrityRun | null
  history: IntegrityRun[]
  next: string | null
  progress: { running: boolean; checked: number; total: number }
}

// ---- sidecars -------------------------------------------------------------------------------

export interface SidecarState {
  enabled: boolean
  root: string
  files: number
  lastWritten: string | null
  running: boolean
  lastRebuild: { written: number; unchanged: number; removed: number; failed: number; at: string; error?: string } | null
}

// ---- updates --------------------------------------------------------------------------------

export interface UpdateStatus {
  /** False when no release source is configured: the feature stays hidden. */
  available: boolean
  enabled: boolean
  source: string
  current: string
  checkedAt?: string
  latest?: string
  url?: string
  name?: string
  notes?: string
  published?: string
  error?: string
  dismissed?: string
  updateAvailable: boolean
  notice: boolean
}

// ---- backups ----------------------------------------------------------------------------------

export type BackupTargetKind = 'local' | 's3' | 'sftp' | 'remote'

export interface BackupTarget {
  kind: BackupTargetKind
  dir: string
  provider?: string
  endpoint?: string
  region?: string
  bucket?: string
  accessKey?: string
  host?: string
  port?: number
  user?: string
  remoteId?: string
}

export interface BackupConfig {
  enabled: boolean
  schedule: string
  keep: number
  compression: 'zstd' | 'gzip'
  includes: { originals: boolean; archives: boolean; thumbnails: boolean }
  target: BackupTarget
  hasPassphrase: boolean
  hasSecretKey: boolean
  hasPassword: boolean
  hasKey: boolean
}

export interface BackupConfigWrite {
  enabled: boolean
  schedule: string
  keep: number
  compression: 'zstd' | 'gzip'
  includes: { originals: boolean; archives: boolean; thumbnails: boolean }
  target: BackupTarget
  /** Only sent when changed; empty keeps the stored value. */
  passphrase?: string
  s3Secret?: string
  sftpPassword?: string
  sftpKey?: string
}

export interface BackupRun {
  id: ID
  startedAt: string
  finishedAt: string | null
  status: 'running' | 'ok' | 'failed'
  triggeredBy: string
  name: string
  target: string
  sizeBytes: number
  documents: number
  includes: { originals: boolean; archives: boolean; thumbnails: boolean }
  error?: string
  available: boolean
  verifiedAt: string | null
  verifyError?: string
}

export interface BackupHealth {
  enabled: boolean
  schedule: string
  lastSuccess: string | null
  lastFailure?: string
  never: boolean
  overdue: boolean
  next: string | null
  running: boolean
}

export interface BackupList {
  items: BackupRun[]
  health: BackupHealth
  running: boolean
}

export interface BackupVerifyResult {
  ok: boolean
  error?: string
  run: BackupRun
  contents?: { createdAt: string; version: string; dialect: string; documents: number; files: number; bytes: number; missing: number; secretKey: boolean }
}

export interface CloudRemote {
  id: ID
  name: string
  provider: string
  path: string
  connected: boolean
}

// ---- health (home page) ------------------------------------------------------------------

export interface SystemHealth {
  backup?: BackupHealth
  integrity?: { status: string; problemCount: number; finishedAt: string | null; filesChecked: number; id: ID }
  update?: { available: boolean; notice: boolean; latest: string; url: string }
}

// ---- logs ---------------------------------------------------------------------------------------

export type LogLevel = 'debug' | 'info' | 'warn' | 'error'

export interface LogEntry {
  seq: number
  time: string
  level: string
  msg: string
  attrs?: string
}

export interface LogQuery {
  level?: LogLevel
  q?: string
  after?: number
  limit?: number
}

export const reliability = {
  config: () => http.get<SystemConfig>('/system/config'),
  saveConfig: (body: SystemConfigWrite) => http.put<SystemConfig>('/system/config', body),
  resources: () => http.get<SystemResources>('/system/resources'),
  health: () => http.get<SystemHealth>('/system/health'),

  integrity: () => http.get<IntegrityState>('/system/integrity'),
  integrityRun: (id: ID) => http.get<IntegrityRun>(`/system/integrity/${enc(id)}`),
  runIntegrity: () => http.post<{ progress: IntegrityState['progress'] }>('/system/integrity/run'),

  sidecars: () => http.get<SidecarState>('/system/sidecars'),
  rebuildSidecars: () => http.post<SidecarState>('/system/sidecars/rebuild'),

  updates: () => http.get<UpdateStatus>('/system/updates'),
  checkUpdates: () => http.post<UpdateStatus>('/system/updates/check'),
  dismissUpdates: () => http.post<UpdateStatus>('/system/updates/dismiss'),

  logs: (q: LogQuery, signal?: AbortSignal) =>
    http.get<{ entries: LogEntry[]; capacity: number }>('/logs', { query: { ...q }, signal }),
  logsDownloadUrl: (q: Pick<LogQuery, 'level' | 'q'>) => apiUrl('/logs/download', { ...q }),
  logsStreamUrl: (q: Pick<LogQuery, 'level' | 'q' | 'after'>) => apiUrl('/logs/stream', { ...q }),

  backups: {
    config: () => http.get<BackupConfig>('/backups/config'),
    saveConfig: (body: BackupConfigWrite) => http.put<BackupConfig>('/backups/config', body),
    list: () => http.get<BackupList>('/backups'),
    run: () => http.post<{ running: boolean }>('/backups/run'),
    testTarget: () => http.post<{ ok: boolean; error?: string }>('/backups/test-target'),
    remotes: () => http.get<Items<CloudRemote>>('/backups/remotes'),
    verify: (id: ID) => http.post<BackupVerifyResult>(`/backups/${enc(id)}/verify`),
    downloadUrl: (id: ID) => apiUrl(`/backups/${enc(id)}/download`),
  },
}

/** Restores a backup into a fresh instance (setup wizard). The passphrase is sent before the file so it can be streamed. */
export async function restoreFromBackup(file: File, passphrase: string): Promise<{ ok: boolean; documents: number; createdAt: string; version: string }> {
  const form = new FormData()
  form.append('passphrase', passphrase)
  form.append('file', file, file.name)
  const res = await fetch(apiUrl('/setup/restore'), {
    method: 'POST',
    headers: { ...baseHeaders },
    credentials: 'include',
    body: form,
  })
  if (!res.ok) throw await parseError(res)
  return res.json()
}
