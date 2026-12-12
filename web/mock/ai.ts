import { db, liveDocs, onResetDb, toDocument, type DocRecord } from './db'

type Suggestion = {
  id: string
  documentId: string
  field: string
  value: unknown
  label: string
  status: string
}

const pending = new Map<string, Suggestion[]>()
const chats = new Map<string, { id: string; title: string; messages: { id: string; role: string; content: string; citations: unknown[]; createdAt: string }[] }>()

function freshConfig() {
  return {
    enabled: false,
    localOnly: false,
    provider: '' as '' | 'ollama' | 'openai' | 'anthropic',
    neighborK: 8,
    ollama: { baseUrl: 'http://127.0.0.1:11434', model: '', embedModel: '' },
    openai: { baseUrl: 'https://api.openai.com/v1', model: '', embedModel: '' },
    anthropic: { model: '' },
    hasOpenaiKey: false,
    hasAnthropicKey: false,
    vectorBackend: 'blob',
  }
}

let aiConfig = freshConfig()

onResetDb.push(() => {
  pending.clear()
  chats.clear()
  aiConfig = freshConfig()
})

type Route = (method: string, path: string, handler: (req: Request, url: URL, params: string[]) => Promise<Response> | Response) => void

function findDoc(id: string): DocRecord {
  const doc = liveDocs().find((item) => item.id === id)
  if (!doc) throw new Error('missing')
  return doc
}

export function registerAIRoutes(
  route: Route,
  h: {
    json: (body: unknown, status?: number) => Response
    bad: (message: string) => Error
    notFound: (what?: string) => Error
    forbidden: (message?: string) => Error
  },
): void {
  route('GET', '/ai/settings', () => {
    if (db.session?.role !== 'admin') throw h.forbidden()
    return h.json(aiConfig)
  })
  route('PUT', '/ai/settings', async (req) => {
    if (db.session?.role !== 'admin') throw h.forbidden()
    const body = (await req.json()) as typeof aiConfig & { openaiApiKey?: string; anthropicApiKey?: string }
    if (body.localOnly && (body.provider === 'anthropic' || (body.provider === 'openai' && !isLocal(body.openai?.baseUrl)))) {
      throw h.bad('local-only mode refuses cloud providers')
    }
    aiConfig = {
      ...aiConfig,
      enabled: !!body.enabled,
      localOnly: !!body.localOnly,
      provider: body.provider || '',
      neighborK: body.neighborK || 8,
      ollama: body.ollama ?? aiConfig.ollama,
      openai: body.openai ?? aiConfig.openai,
      anthropic: body.anthropic ?? aiConfig.anthropic,
      hasOpenaiKey: aiConfig.hasOpenaiKey || !!body.openaiApiKey,
      hasAnthropicKey: aiConfig.hasAnthropicKey || !!body.anthropicApiKey,
      vectorBackend: 'blob',
    }
    return h.json(aiConfig)
  })
  route('POST', '/ai/test', () => {
    if (db.session?.role !== 'admin') throw h.forbidden()
    if (!aiConfig.enabled || !aiConfig.provider) throw h.bad('ai is off')
    return h.json({ provider: aiConfig.provider })
  })
  route('GET', '/documents/:id/suggestions', (_req, _url, [id]) => {
    if (!liveDocs().some((doc) => doc.id === id)) throw h.notFound('Document')
    return h.json({ items: pending.get(id ?? '') ?? [] })
  })
  route('POST', '/documents/:id/suggestions', async (req, _url, [id]) => {
    const doc = liveDocs().find((item) => item.id === id)
    if (!doc) throw h.notFound('Document')
    const body = (await req.json().catch(() => ({}))) as { dismiss?: string[] }
    if (body.dismiss?.length) {
      const left = (pending.get(doc.id) ?? []).filter((item) => !body.dismiss!.includes(item.field))
      pending.set(doc.id, left)
      return h.json({ items: left })
    }
    if (doc.excludeFromAi) throw h.bad('document is excluded from AI')
    const items: Suggestion[] = [
      { id: `sug_${doc.id}_title`, documentId: doc.id, field: 'title', value: `${doc.title} (suggested)`, label: `${doc.title} (suggested)`, status: 'pending' },
    ]
    pending.set(doc.id, items)
    return h.json({ jobId: `job_${doc.id}` }, 202)
  })
  route('POST', '/documents/:id/suggestions/apply', async (req, _url, [id]) => {
    let doc: DocRecord
    try {
      doc = findDoc(id ?? '')
    } catch {
      throw h.notFound('Document')
    }
    const body = (await req.json()) as { fields?: string[] }
    if (!body.fields?.length) throw h.bad('fields is required')
    const items = pending.get(doc.id) ?? []
    const applied: string[] = []
    for (const field of body.fields) {
      const item = items.find((s) => s.field === field)
      if (!item) continue
      if (field === 'title' && typeof item.value === 'string') doc.title = item.value
      applied.push(field)
    }
    pending.set(doc.id, items.filter((item) => !applied.includes(item.field)))
    doc.updatedAt = new Date().toISOString()
    return h.json({ applied, document: toDocument(doc) })
  })
  route('POST', '/chat', async (req) => {
    const body = (await req.json()) as { message?: string; conversationId?: string }
    const message = (body.message ?? '').trim()
    if (!message) throw h.bad('message is required')
    if (!aiConfig.enabled) throw h.bad('ai is off')
    let id = body.conversationId || ''
    if (!id || !chats.has(id)) {
      id = `chat_${++db.seq.id}`
      chats.set(id, { id, title: message.slice(0, 80), messages: [] })
    }
    const conv = chats.get(id)!
    const now = new Date().toISOString()
    conv.messages.push({ id: `m_${conv.messages.length}`, role: 'user', content: message, citations: [], createdAt: now })
    const first = db.docs.find((d) => !d.deletedAt && !d.excludeFromAi)
    const citations = first ? [{ documentId: first.id, page: 1, snippet: first.title, title: first.title }] : []
    const answer = first ? `From “${first.title}”.` : 'I cannot tell from the archive.'
    conv.messages.push({ id: `m_${conv.messages.length}`, role: 'assistant', content: answer, citations, createdAt: now })
    return h.json({ conversationId: id, answer, citations })
  })
  route('GET', '/chat/:id', (_req, _url, [id]) => {
    const conv = chats.get(id ?? '')
    if (!conv) throw h.notFound('conversation')
    return h.json(conv)
  })
}

function isLocal(raw: string | undefined): boolean {
  if (!raw) return false
  try {
    const host = new URL(raw).hostname
    return host === 'localhost' || host === '127.0.0.1' || host === '::1' || host.endsWith('.local')
  } catch {
    return false
  }
}
