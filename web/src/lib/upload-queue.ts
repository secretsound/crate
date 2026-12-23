import type { ID } from '@/api'

/** Files waiting to upload. `sending` is in flight; `failed` stayed on the device. */
export type QueueStatus = 'waiting' | 'sending' | 'failed'

export interface UploadQueueRecord {
  id: string
  filename: string
  mime: string
  size: number
  folderId: ID | null
  title?: string
  status: QueueStatus
  /** Network failures are retried. Other failures wait for the user. */
  retryable: boolean
  attempts: number
  error?: string
  createdAt: number
  blob: Blob
}

export type UploadQueuePatch = Partial<
  Pick<UploadQueueRecord, 'status' | 'retryable' | 'attempts' | 'error' | 'title' | 'folderId'>
>

export interface UploadQueueDb {
  list(): Promise<UploadQueueRecord[]>
  put(record: UploadQueueRecord): Promise<void>
  patch(id: string, patch: UploadQueuePatch): Promise<void>
  remove(id: string): Promise<void>
}

/** Online uploads go straight to the server. Offline ones are stored first. */
export function planIncoming(online: boolean): 'send' | 'enqueue' {
  return online ? 'send' : 'enqueue'
}

export function isNetworkFailure(err: unknown): boolean {
  if (!err || typeof err !== 'object') return false
  const status = 'status' in err && typeof err.status === 'number' ? err.status : undefined
  const code = 'code' in err && typeof err.code === 'string' ? err.code : undefined
  if (status === 0 || code === 'network_error') return true
  if (err instanceof TypeError) {
    const msg = err.message.toLowerCase()
    return msg.includes('fetch') || msg.includes('network') || msg.includes('load failed')
  }
  return false
}

export interface FailureDecision {
  status: 'waiting' | 'failed'
  retryable: boolean
  /** Retry on a timer. Offline files wait for the browser `online` event instead. */
  scheduleRetry: boolean
}

/** Keep the file. Retry only when the failure was the network. */
export function afterSendFailure(online: boolean, err: unknown): FailureDecision {
  if (!isNetworkFailure(err)) return { status: 'failed', retryable: false, scheduleRetry: false }
  if (!online) return { status: 'waiting', retryable: true, scheduleRetry: false }
  return { status: 'failed', retryable: true, scheduleRetry: true }
}

const BACKOFF_MS = [2_000, 5_000, 15_000, 30_000]

/** Delay before the next automatic attempt. `attempts` is how many tries have failed. */
export function backoffMs(attempts: number): number {
  const index = Math.min(Math.max(attempts, 1), BACKOFF_MS.length) - 1
  return BACKOFF_MS[index] ?? BACKOFF_MS[BACKOFF_MS.length - 1]!
}

export function sortQueue(records: readonly UploadQueueRecord[]): UploadQueueRecord[] {
  return records.slice().sort((a, b) => a.createdAt - b.createdAt || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
}

/** A crashed send is still on disk. Try it again instead of leaving it stuck on "sending". */
export async function recoverInterrupted(db: UploadQueueDb): Promise<void> {
  for (const item of await db.list()) {
    if (item.status === 'sending') await db.patch(item.id, { status: 'waiting' })
  }
}

/** Move retryable failures back to the front of the queue. */
export async function promoteRetryable(db: UploadQueueDb): Promise<number> {
  let n = 0
  for (const item of await db.list()) {
    if (item.status === 'failed' && item.retryable) {
      await db.patch(item.id, { status: 'waiting', error: undefined })
      n++
    }
  }
  return n
}

export interface FlushHooks {
  online: () => boolean
  send: (record: UploadQueueRecord, report: (fraction: number) => void) => Promise<void>
  onItem?: (record: UploadQueueRecord) => void
  describeError?: (err: unknown) => string
}

export interface FlushResult {
  sent: string[]
  retry: { attempts: number } | null
}

function described(hooks: FlushHooks, err: unknown): string {
  if (hooks.describeError) return hooks.describeError(err)
  return err instanceof Error && err.message ? err.message : 'Network error'
}

/**
 * Sends every `waiting` file, one at a time. Successful files are removed.
 * Network errors stay in the database. Other errors stay as `failed`.
 */
export async function flushWaiting(db: UploadQueueDb, hooks: FlushHooks): Promise<FlushResult> {
  const sent: string[] = []
  let retry: FlushResult['retry'] = null
  const attempted = new Set<string>()

  for (let n = 0; n < 500; n++) {
    if (!hooks.online()) break
    const next = (await db.list()).find((item) => item.status === 'waiting' && !attempted.has(item.id))
    if (!next) break
    attempted.add(next.id)

    const sending: UploadQueueRecord = { ...next, status: 'sending', error: undefined }
    await db.patch(next.id, { status: 'sending', error: undefined })
    hooks.onItem?.(sending)

    try {
      await hooks.send(sending, () => {})
    } catch (err) {
      const decision = afterSendFailure(hooks.online(), err)
      const updated: UploadQueueRecord = {
        ...next,
        status: decision.status,
        retryable: decision.retryable,
        attempts: next.attempts + 1,
        error: described(hooks, err),
      }
      await db.patch(next.id, {
        status: updated.status,
        retryable: updated.retryable,
        attempts: updated.attempts,
        error: updated.error,
      })
      hooks.onItem?.(updated)
      if (decision.scheduleRetry) retry = { attempts: updated.attempts }
      if (decision.status === 'waiting') break
      continue
    }

    try {
      await db.remove(next.id)
    } catch {
      // The server has the file. Put the row back to waiting so a reload can
      // drop it, without sending it again in this pass.
      await db.patch(next.id, { status: 'waiting' }).catch(() => {})
    }
    sent.push(next.id)
  }

  return { sent, retry }
}

/** In-memory queue. Tests share the map to prove a later reader still sees the files. */
export function memoryUploadQueue(rows: Map<string, UploadQueueRecord> = new Map()): UploadQueueDb {
  return {
    async list() {
      return sortQueue([...rows.values()])
    },
    async put(record) {
      rows.set(record.id, record)
    },
    async patch(id, patch) {
      const current = rows.get(id)
      if (!current) return
      const next: UploadQueueRecord = { ...current, ...patch, id }
      if (patch.error === undefined && 'error' in patch) delete next.error
      rows.set(id, next)
    },
    async remove(id) {
      rows.delete(id)
    },
  }
}

const DB_NAME = 'crate-upload-queue'
const STORE = 'files'
const VERSION = 1

let opened: Promise<IDBDatabase> | null = null

function openDatabase(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, VERSION)
    req.onupgradeneeded = () => {
      const db = req.result
      if (!db.objectStoreNames.contains(STORE)) db.createObjectStore(STORE, { keyPath: 'id' })
    }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error ?? new Error('Could not open the upload queue'))
  })
}

function database(): Promise<IDBDatabase> {
  if (!opened) {
    opened = openDatabase().catch((err) => {
      opened = null
      throw err
    })
  }
  return opened
}

/** Drop properties IndexedDB cannot clone. */
function cloneable(record: UploadQueueRecord): UploadQueueRecord {
  const next = { ...record }
  if (next.error === undefined) delete next.error
  if (next.title === undefined) delete next.title
  return next
}

function requestDone(tx: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error ?? new Error('Upload queue write failed'))
    tx.onabort = () => reject(tx.error ?? new Error('Upload queue write aborted'))
  })
}

/** Persists queued files across reloads. */
export function indexedDbUploadQueue(): UploadQueueDb {
  return {
    async list() {
      const db = await database()
      const tx = db.transaction(STORE, 'readonly')
      const req = tx.objectStore(STORE).getAll()
      const rows = await new Promise<UploadQueueRecord[]>((resolve, reject) => {
        req.onsuccess = () => resolve(req.result as UploadQueueRecord[])
        req.onerror = () => reject(req.error ?? new Error('Could not read the upload queue'))
      })
      return sortQueue(rows)
    },
    async put(record) {
      const db = await database()
      const tx = db.transaction(STORE, 'readwrite')
      tx.objectStore(STORE).put(cloneable(record))
      await requestDone(tx)
    },
    async patch(id, patch) {
      const db = await database()
      const tx = db.transaction(STORE, 'readwrite')
      const store = tx.objectStore(STORE)
      const req = store.get(id)
      req.onsuccess = () => {
        const current = req.result as UploadQueueRecord | undefined
        if (!current) return
        const next = cloneable({ ...current, ...patch, id })
        if ('error' in patch && patch.error === undefined) delete next.error
        store.put(next)
      }
      await requestDone(tx)
    },
    async remove(id) {
      const db = await database()
      const tx = db.transaction(STORE, 'readwrite')
      tx.objectStore(STORE).delete(id)
      await requestDone(tx)
    },
  }
}

/** Opens IndexedDB, or an in-memory queue when it isn't available. */
export async function openUploadQueue(): Promise<UploadQueueDb> {
  if (typeof indexedDB === 'undefined') return memoryUploadQueue()
  try {
    const db = indexedDbUploadQueue()
    await db.list()
    return db
  } catch {
    return memoryUploadQueue()
  }
}
