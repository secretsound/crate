import type { DocumentEvent, JobEvent } from '../src/api/types'

export type MockEvent = { event: 'job'; data: JobEvent } | { event: 'document'; data: DocumentEvent }

type Listener = (e: MockEvent) => void

const listeners = new Set<Listener>()

export function subscribe(fn: Listener): () => void {
  listeners.add(fn)
  return () => listeners.delete(fn)
}

export function emitJob(data: JobEvent): void {
  for (const fn of listeners) fn({ event: 'job', data })
}

export function emitDocument(type: DocumentEvent['type'], id: string): void {
  for (const fn of listeners) fn({ event: 'document', data: { type, id } })
}

export function formatSse(e: MockEvent): string {
  return `event: ${e.event}\ndata: ${JSON.stringify(e.data)}\n\n`
}
