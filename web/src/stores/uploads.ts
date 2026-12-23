import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import * as api from '@/api'
import type { ID, JobEvent, JobStage, UploadedDocument } from '@/api'
import { i18n } from '@/i18n'
import { errorMessage, notifyError } from '@/lib/notify'
import {
  backoffMs,
  flushWaiting,
  isNetworkFailure,
  openUploadQueue,
  planIncoming,
  promoteRetryable,
  recoverInterrupted,
  type UploadQueueDb,
  type UploadQueueRecord,
} from '@/lib/upload-queue'
import { toast } from 'vue-sonner'
import { queryClient } from '@/queries/client'
import { invalidateDocumentData } from '@/queries/cache'

export type TrayStage = 'uploading' | 'waiting' | 'sending' | JobStage | 'duplicate'

export interface TrayItem {
  key: string
  filename: string
  size: number
  stage: TrayStage
  /** 0..1 within the current stage, or overall for processing */
  progress: number
  documentId?: ID
  jobId?: ID
  error?: string
  startedAt: number
  /** Set while the file is still stored in the offline queue. */
  queueId?: string
}

export type UploadResult = 'sent' | 'queued' | 'error'

export const ACTIVE_STAGES: TrayStage[] = ['uploading', 'sending', 'waiting', 'queued', 'extracting', 'ocr', 'thumbnail', 'indexing']

let seq = 0

function onlineNow(): boolean {
  return typeof navigator === 'undefined' ? true : navigator.onLine
}

function stageFor(record: UploadQueueRecord): TrayStage {
  if (record.status === 'sending') return 'sending'
  if (record.status === 'failed') return 'failed'
  return 'waiting'
}

export const useUploads = defineStore('uploads', () => {
  const items = ref<TrayItem[]>([])
  const trayOpen = ref(false)

  const active = computed(() => items.value.filter((i) => ACTIVE_STAGES.includes(i.stage)))
  const hasFinished = computed(() => items.value.some((i) => !ACTIVE_STAGES.includes(i.stage) && !i.queueId))
  const overallProgress = computed(() => {
    if (!active.value.length) return null
    const moving = active.value.filter((i) => i.stage === 'uploading' || i.stage === 'sending')
    if (!moving.length) return 0
    return moving.reduce((sum, i) => sum + i.progress, 0) / moving.length
  })

  let dbPromise: Promise<UploadQueueDb> | null = null
  function db(): Promise<UploadQueueDb> {
    if (!dbPromise) dbPromise = openUploadQueue()
    return dbPromise
  }

  let flushing = false
  let flushAgain = false
  let retryTimer: ReturnType<typeof setTimeout> | null = null
  let started = false

  function update(key: string, patch: Partial<TrayItem>) {
    const i = items.value.findIndex((x) => x.key === key)
    if (i >= 0) items.value[i] = { ...items.value[i]!, ...patch }
  }

  function upsertQueueTray(record: UploadQueueRecord) {
    const existing = items.value.find((item) => item.queueId === record.id)
    const next: TrayItem = {
      key: existing?.key ?? `q-${record.id}`,
      filename: record.filename,
      size: record.size,
      stage: stageFor(record),
      progress: record.status === 'sending' ? (existing?.progress ?? 0) : 0,
      error: record.error,
      startedAt: record.createdAt,
      queueId: record.id,
    }
    if (existing) update(existing.key, next)
    else items.value = [next, ...items.value]
  }

  async function syncQueueTray(database: UploadQueueDb) {
    const records = await database.list()
    const ids = new Set(records.map((record) => record.id))
    items.value = items.value.filter((item) => !item.queueId || ids.has(item.queueId))
    for (const record of records) upsertQueueTray(record)
  }

  function adoptUpload(key: string, doc: UploadedDocument) {
    const t = i18n.global.t
    const item = items.value.find((entry) => entry.key === key)
    if (!item) return
    if (doc.duplicate) {
      update(key, { stage: 'duplicate', progress: 1, documentId: doc.id, error: undefined, queueId: undefined })
      toast(t('toasts.duplicate', { name: item.filename }))
      return
    }
    const early = items.value.find((entry) => entry.documentId === doc.id && entry.key !== key)
    if (early) items.value = items.value.filter((entry) => entry.key !== early.key)
    update(key, {
      documentId: doc.id,
      jobId: early?.jobId,
      stage: early ? early.stage : doc.status === 'ready' ? 'done' : 'queued',
      progress: early ? early.progress : 0,
      error: early?.error,
      queueId: undefined,
    })
  }

  function scheduleRetry(attempts: number) {
    if (retryTimer != null || typeof window === 'undefined') return
    retryTimer = setTimeout(() => {
      retryTimer = null
      void onOnline()
    }, backoffMs(attempts))
  }

  async function flush() {
    if (flushing) {
      flushAgain = true
      return
    }
    flushing = true
    try {
      do {
        flushAgain = false
        const database = await db()
        const result = await flushWaiting(database, {
          online: onlineNow,
          describeError: (err) => errorMessage(err),
          onItem: (record) => upsertQueueTray(record),
          send: async (record, report) => {
            const file = new File([record.blob], record.filename, { type: record.mime || 'application/octet-stream' })
            const created = await api.uploadDocuments([file], {
              folderId: record.folderId,
              title: record.title,
              onProgress: (fraction) => {
                report(fraction)
                const row = items.value.find((item) => item.queueId === record.id)
                if (row) update(row.key, { stage: 'sending', progress: fraction })
              },
            })
            const doc = created[0]
            if (!doc) throw new api.ApiError(502, 'empty_upload', 'Empty upload response')
            const row = items.value.find((item) => item.queueId === record.id)
            if (row) adoptUpload(row.key, doc)
            void invalidateDocumentData(queryClient)
          },
        })
        await syncQueueTray(database)
        if (result.retry) scheduleRetry(result.retry.attempts)
      } while (flushAgain)
    } finally {
      flushing = false
    }
  }

  async function onOnline() {
    if (!onlineNow()) return
    const database = await db()
    await promoteRetryable(database)
    await syncQueueTray(database)
    await flush()
  }

  async function enqueueFiles(
    files: File[],
    folderId: ID | null,
    opts: { status: 'waiting' | 'failed'; retryable: boolean; attempts: number; error?: string },
  ) {
    const database = await db()
    const t = i18n.global.t
    const startedAt = Date.now()
    for (let i = 0; i < files.length; i++) {
      const file = files[i]!
      const record: UploadQueueRecord = {
        id: typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : `q-${startedAt}-${i}`,
        filename: file.name || 'document',
        mime: file.type || 'application/octet-stream',
        size: file.size,
        folderId,
        status: opts.status,
        retryable: opts.retryable,
        attempts: opts.attempts,
        createdAt: startedAt + i,
        blob: file,
      }
      if (opts.error) record.error = opts.error
      await database.put(record)
      upsertQueueTray(record)
    }
    const key = opts.status === 'failed' ? 'toasts.queuedRetry' : 'toasts.queuedOffline'
    toast(t(key, { count: files.length }, files.length))
  }

  function start() {
    if (started || typeof window === 'undefined') return
    started = true
    window.addEventListener('online', () => void onOnline())
    void (async () => {
      const database = await db()
      await recoverInterrupted(database)
      if (onlineNow()) await promoteRetryable(database)
      await syncQueueTray(database)
      if (onlineNow()) await flush()
    })()
  }

  async function upload(files: File[], folderId: ID | null = null): Promise<UploadResult> {
    start()
    if (!files.length) return 'sent'
    const t = i18n.global.t

    // Offline files are stored and sent later. Online files upload immediately.
    if (planIncoming(onlineNow()) === 'enqueue') {
      try {
        await enqueueFiles(files, folderId, { status: 'waiting', retryable: true, attempts: 0 })
        return 'queued'
      } catch (err) {
        notifyError(t('toasts.uploadFailed'), err)
        return 'error'
      }
    }

    const batch: TrayItem[] = files.map((f) => ({
      key: `u${++seq}`,
      filename: f.name,
      size: f.size,
      stage: 'uploading',
      progress: 0,
      startedAt: Date.now(),
    }))
    items.value = [...batch, ...items.value]
    toast(t('toasts.uploadStarted', { count: files.length }, files.length))

    try {
      const created = await api.uploadDocuments(files, {
        folderId,
        onProgress: (fraction) => batch.forEach((b) => update(b.key, { progress: fraction })),
      })
      created.forEach((doc, idx) => {
        const item = batch[idx]
        if (item) adoptUpload(item.key, doc)
      })
      void invalidateDocumentData(queryClient)
      return 'sent'
    } catch (err) {
      if (isNetworkFailure(err)) {
        const online = onlineNow()
        try {
          await enqueueFiles(files, folderId, {
            status: online ? 'failed' : 'waiting',
            retryable: true,
            attempts: online ? 1 : 0,
            error: online ? errorMessage(err) : undefined,
          })
          const keys = new Set(batch.map((item) => item.key))
          items.value = items.value.filter((item) => !keys.has(item.key))
          if (online) scheduleRetry(1)
          return 'queued'
        } catch (persistErr) {
          batch.forEach((b) => update(b.key, { stage: 'failed', error: errorMessage(err) }))
          notifyError(t('toasts.uploadFailed'), persistErr)
          return 'error'
        }
      }
      batch.forEach((b) => update(b.key, { stage: 'failed', error: errorMessage(err) }))
      notifyError(t('toasts.uploadFailed'), err)
      return 'error'
    }
  }

  async function retryQueued(id: string) {
    const database = await db()
    const record = (await database.list()).find((item) => item.id === id)
    if (!record) return
    await database.patch(id, { status: 'waiting', retryable: true, error: undefined })
    upsertQueueTray({ ...record, status: 'waiting', retryable: true, error: undefined })
    if (!onlineNow()) {
      toast(i18n.global.t('toasts.queuedOffline', { count: 1 }, 1))
      return
    }
    await flush()
  }

  async function discardQueued(id: string) {
    const database = await db()
    await database.remove(id)
    items.value = items.value.filter((item) => item.queueId !== id)
  }

  function onJob(e: JobEvent) {
    const t = i18n.global.t
    let item =
      items.value.find((i) => i.jobId === e.jobId) ??
      items.value.find((i) => i.documentId === e.documentId && i.stage !== 'duplicate')
    if (!item) {
      // a job from elsewhere (another tab, email, consume folder) - show it too
      item = {
        key: `j${e.jobId}`,
        filename: e.filename,
        size: 0,
        stage: e.stage,
        progress: e.progress,
        startedAt: Date.now(),
      }
      items.value = [item, ...items.value]
    }
    const wasDone = item.stage === 'done' || item.stage === 'failed'
    update(item.key, {
      jobId: e.jobId,
      documentId: e.documentId,
      stage: e.stage,
      progress: e.progress,
      error: e.error,
    })
    if (!wasDone && e.stage === 'done') toast.success(t('toasts.processed', { name: e.filename }))
    if (!wasDone && e.stage === 'failed')
      toast.error(t('toasts.processFailed', { name: e.filename }), { description: e.error })
  }

  function clearFinished() {
    items.value = items.value.filter((i) => ACTIVE_STAGES.includes(i.stage) || !!i.queueId)
  }

  start()

  return {
    items,
    trayOpen,
    active,
    hasFinished,
    overallProgress,
    upload,
    onJob,
    clearFinished,
    retryQueued,
    discardQueued,
  }
})
