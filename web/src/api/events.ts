import { apiUrl } from './client'
import type { DocumentEvent, JobEvent } from './types'

export interface EventHandlers {
  job?: (e: JobEvent) => void
  document?: (e: DocumentEvent) => void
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
  source.onopen = () => handlers.open?.()
  source.onerror = () => handlers.error?.()

  return () => source.close()
}
