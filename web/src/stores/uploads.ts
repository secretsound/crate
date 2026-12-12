import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import * as api from '@/api'
import type { ID, JobEvent, JobStage } from '@/api'
import { i18n } from '@/i18n'
import { notifyError } from '@/lib/notify'
import { toast } from 'vue-sonner'
import { queryClient } from '@/queries/client'
import { invalidateDocumentData } from '@/queries/cache'

export type TrayStage = 'uploading' | JobStage | 'duplicate'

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
}

export const ACTIVE_STAGES: TrayStage[] = ['uploading', 'queued', 'extracting', 'ocr', 'thumbnail', 'indexing']

let seq = 0

export const useUploads = defineStore('uploads', () => {
  const items = ref<TrayItem[]>([])
  const trayOpen = ref(false)

  const active = computed(() => items.value.filter((i) => ACTIVE_STAGES.includes(i.stage)))
  const hasFinished = computed(() => items.value.some((i) => !ACTIVE_STAGES.includes(i.stage)))
  const overallProgress = computed(() => {
    if (!active.value.length) return null
    return active.value.reduce((sum, i) => sum + i.progress, 0) / active.value.length
  })

  function update(key: string, patch: Partial<TrayItem>) {
    const i = items.value.findIndex((x) => x.key === key)
    if (i >= 0) items.value[i] = { ...items.value[i]!, ...patch }
  }

  async function upload(files: File[], folderId: ID | null = null) {
    if (!files.length) return
    const t = i18n.global.t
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
        if (!item) return
        if (doc.duplicate) {
          update(item.key, { stage: 'duplicate', progress: 1, documentId: doc.id })
          toast(t('toasts.duplicate', { name: item.filename }))
        } else {
          // job events may have arrived before the HTTP response; adopt them
          const early = items.value.find((x) => x.documentId === doc.id && x.key !== item.key)
          if (early) items.value = items.value.filter((x) => x.key !== early.key)
          update(item.key, {
            documentId: doc.id,
            jobId: early?.jobId,
            stage: early ? early.stage : doc.status === 'ready' ? 'done' : 'queued',
            progress: early ? early.progress : 0,
            error: early?.error,
          })
        }
      })
      void invalidateDocumentData(queryClient)
    } catch (err) {
      batch.forEach((b) => update(b.key, { stage: 'failed', error: (err as Error).message }))
      notifyError(t('toasts.uploadFailed'), err)
    }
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
    items.value = items.value.filter((i) => ACTIVE_STAGES.includes(i.stage))
  }

  return { items, trayOpen, active, hasFinished, overallProgress, upload, onJob, clearFinished }
})
