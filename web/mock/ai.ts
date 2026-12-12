import { db, liveDocs, onResetDb, toDocument, type DocRecord } from './db'

type Suggestion = {
  id: string
  documentId: string
  field: string
  value: unknown
  label: string
  status: string
  confidence?: number
  source?: string
  target?: string
  isNew?: boolean
  auto?: boolean
}

const pending = new Map<string, Suggestion[]>()
const chats = new Map<string, { id: string; title: string; messages: { id: string; role: string; content: string; citations: unknown[]; createdAt: string }[] }>()

type Provider = '' | 'ollama' | 'openai' | 'anthropic'
type Role = { provider: Provider; baseUrl: string; model: string; hasKey: boolean; apiKey?: string }

function freshRole(): Role {
  return { provider: '', baseUrl: '', model: '', hasKey: false }
}

function freshConfig() {
  return {
    enabled: false,
    localOnly: false,
    neighborK: 8,
    embedding: freshRole(),
    language: freshRole(),
    matching: {
      autoApplyThreshold: 0.82,
      suggestThreshold: 0.6,
      targets: { tags: true, entities: true, senders: true, kinds: true, folders: false },
      allowCreateNew: true,
      useLanguageModel: true,
      maxCandidates: 8,
    },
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
    const body = (await req.json()) as Partial<typeof aiConfig> & { embedding?: Role; language?: Role }
    const merge = (cur: Role, next: Role | undefined, embed: boolean): Role => {
      if (!next) return cur
      if (embed && next.provider === 'anthropic') throw h.bad('anthropic does not create embeddings')
      if (body.localOnly && (next.provider === 'anthropic' || (next.provider === 'openai' && !isLocal(next.baseUrl)))) {
        throw h.bad('local-only mode refuses cloud providers')
      }
      const samePlace = cur.provider === next.provider
      return {
        provider: next.provider || '',
        baseUrl: next.baseUrl ?? '',
        model: next.model ?? '',
        hasKey: next.apiKey ? true : samePlace && cur.hasKey,
      }
    }
    const matching = { ...aiConfig.matching, ...(body.matching ?? {}) }
    if (matching.suggestThreshold > matching.autoApplyThreshold) throw h.bad('suggest threshold must not exceed the auto-apply threshold')
    aiConfig = {
      ...aiConfig,
      enabled: !!body.enabled,
      localOnly: !!body.localOnly,
      neighborK: body.neighborK || 8,
      embedding: merge(aiConfig.embedding, body.embedding, true),
      language: merge(aiConfig.language, body.language, false),
      matching,
    }
    return h.json(aiConfig)
  })
  route('POST', '/ai/test', async (req) => {
    if (db.session?.role !== 'admin') throw h.forbidden()
    const body = (await req.json().catch(() => ({}))) as { role?: 'embedding' | 'language'; config?: Partial<Role> }
    const role = body.role ?? 'language'
    const cfg = { ...aiConfig[role], ...(body.config ?? {}) }
    if (!cfg.provider) throw h.bad('choose a provider first')
    if (!cfg.model) throw h.bad('enter a model first')
    const result = { role, provider: cfg.provider, model: cfg.model, millis: 42, ...(role === 'embedding' ? { dims: 768 } : {}) }
    return h.json({ results: [result], provider: cfg.provider })
  })
  route('GET', '/ai/activity', () => {
    if (db.session?.role !== 'admin') throw h.forbidden()
    return h.json({ days: 7, autoApplied: 12, suggested: 9, new: 3, accepted: 6, dismissed: 2 })
  })
  route('POST', '/ai/match/rerun', async (req) => {
    if (db.session?.role !== 'admin') throw h.forbidden()
    const body = (await req.json().catch(() => ({}))) as { scope?: string }
    const scope = body.scope === 'all' ? 'all' : 'unlabeled'
    if (!aiConfig.enabled) throw h.bad('ai is off')
    const docs = liveDocs().filter((d) => !d.excludeFromAi)
    const queued = scope === 'all' ? docs.length : docs.filter((d) => !d.tagIds.length).length
    return h.json({ queued, scope }, 202)
  })
  route('POST', '/ai/match/preview', async (req) => {
    if (db.session?.role !== 'admin') throw h.forbidden()
    const body = (await req.json()) as { documentId?: string }
    const doc = liveDocs().find((d) => d.id === body.documentId)
    if (!doc) throw h.notFound('document')
    const { autoApplyThreshold, suggestThreshold } = aiConfig.matching
    const base = { autoApplyThreshold, suggestThreshold, dryRun: true, documentId: doc.id, title: doc.title }
    if (!aiConfig.enabled) return h.json({ ...base, items: [], skipped: 'AI is turned off.' })
    const sample = [
      { target: 'tag', name: 'Invoice', score: 0.91, source: 'embedding' },
      { target: 'sender', name: 'Acme Utilities', score: 0.71, source: 'embedding' },
      { target: 'kind', name: 'Statement', score: 0.52, source: 'embedding' },
      { target: 'tag', name: 'Quarterly review', score: 0.7, source: 'llm', isNew: true },
    ]
    const items = sample.map((it) => ({
      ...it,
      action: it.isNew ? 'new' : it.score >= autoApplyThreshold ? 'applied' : it.score >= suggestThreshold ? 'suggested' : 'below',
    }))
    return h.json({ ...base, items })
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
    if (aiConfig.enabled) {
      items.push(
        { id: `sug_${doc.id}_tag`, documentId: doc.id, field: 'tag:t1', value: { id: 't1', name: 'Invoice' }, label: 'Invoice', status: 'pending', confidence: 0.71, source: 'embedding', target: 'tag' },
        { id: `sug_${doc.id}_new`, documentId: doc.id, field: 'tag:new:quarterly review', value: { name: 'Quarterly review', new: true }, label: 'Quarterly review', status: 'pending', confidence: 0.64, source: 'llm', target: 'tag', isNew: true },
      )
    }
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
