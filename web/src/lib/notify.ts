import { toast } from 'vue-sonner'
import { ApiError } from '@/api'
import { i18n } from '@/i18n'
import { pendingDeletes } from './pending'

const t = i18n.global.t

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'network_error') return t('errors.network')
    return err.message || t('errors.generic')
  }
  return t('errors.generic')
}

export function notifyError(title: string, err?: unknown) {
  toast.error(title, err === undefined ? undefined : { description: errorMessage(err) })
}

/** Shows a toast with an Undo button. */
export function notifyUndo(message: string, onUndo: () => void, opts: { duration?: number; onExpire?: () => void } = {}) {
  let undone = false
  toast(message, {
    duration: opts.duration ?? 6000,
    action: {
      label: t('common.undo'),
      onClick: () => {
        undone = true
        onUndo()
      },
    },
    onAutoClose: () => {
      if (!undone) opts.onExpire?.()
    },
    onDismiss: () => {
      if (!undone) opts.onExpire?.()
    },
  })
}

export function notify(message: string) {
  toast(message)
}

export function notifySuccess(message: string) {
  toast.success(message)
}

/**
 * Hides something immediately and only commits the delete after the undo window.
 * Used where the API has no restore endpoint (folders, tags…).
 */
export function deferredDelete(opts: {
  message: string
  ids?: string[]
  hide: () => void
  restore: () => void
  commit: () => Promise<unknown>
  delay?: number
}) {
  const ids = opts.ids ?? []
  for (const id of ids) pendingDeletes.add(id)
  const release = () => ids.forEach((id) => pendingDeletes.delete(id))
  opts.hide()
  let settled = false
  const run = () => {
    if (settled) return
    settled = true
    clearTimeout(timer)
    opts
      .commit()
      .catch((err) => {
        opts.restore()
        notifyError(t('toasts.deleteFailed'), err)
      })
      .finally(release)
  }
  const timer = setTimeout(run, (opts.delay ?? 6000) + 500)
  notifyUndo(
    opts.message,
    () => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      release()
      opts.restore()
    },
    { duration: opts.delay ?? 6000, onExpire: run },
  )
}
