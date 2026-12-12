import { apiUrl } from './client'
import type { DocumentEvent, JobEvent } from './types'

export interface EventHandlers {
  job?: (e: JobEvent) => void
  document?: (e: DocumentEvent) => void
  /** In-app notification created or updated. Payload is ignored; the bell refetches. */
  notification?: () => void
  open?: () => void
  error?: () => void
}

/** Subscribes to the server-sent event stream. Returns a disconnect function. */
export function connectEvents(handlers: EventHandlers): () => void {
  if (typeof EventSource === 'undefined') return () => {}
  const source = new EventSource(apiUrl('/events'), { withCredentials: true })

  const parse = <T>(fn?: (data: T) => void) => (e: MessageEvent<string>) => {
    if (!fn) return
    try {
      fn(JSON.parse(e.data) as T)
    } catch {
      // ignore malformed payloads
    }
  }

  source.addEventListener('job', parse(handlers.job) as EventListener)
  source.addEventListener('document', parse(handlers.document) as EventListener)
  source.addEventListener('notification', () => handlers.notification?.())
  source.onopen = () => handlers.open?.()
  source.onerror = () => handlers.error?.()

  // Release the long-lived connection before unload so reloads don't pile up
  // open streams against the browser's per-host connection limit.
  const onPageHide = () => source.close()
  window.addEventListener('pagehide', onPageHide)

  return () => {
    window.removeEventListener('pagehide', onPageHide)
    source.close()
  }
}
