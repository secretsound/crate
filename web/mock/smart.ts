import type { Checklist, ChecklistItem, ChecklistRule, ChecklistTemplate, CalendarFeed, CalendarFilters, DocumentFacts, ExtractionField, Gap, GapState, KindExtraction, Translation, YearReview } from '../src/api/smart'
import { db, excludedFromAi, liveDocs, onResetDb, slugId } from './db'

type Handler = (req: Request, url: URL, params: string[]) => Response | Promise<Response>
type Route = (method: string, path: string, handler: Handler) => void

interface Deps {
  json: (data: unknown, status?: number) => Response
  bad: (message: string) => Error
  notFound: (what?: string) => Error
  noContent: () => Response
}

let feeds: CalendarFeed[] = []
let extractions = new Map<string, KindExtraction>()
let summaries = new Map<string, { summary: string; facts: { label: string; value: string }[]; at: string }>()
let gapList: Gap[] | null = null
let counter = 0
let checklistList: Checklist[] = []

onResetDb.push(() => {
  feeds = []
  extractions = new Map()
  summaries = new Map()
  gapList = null
  counter = 0
  checklistList = []
})

const emptyFilters = (): CalendarFilters => ({ entityIds: [], kindIds: [], tagIds: [] })

function secret(): string {
  counter++
  return `mock${counter.toString().padStart(4, '0')}abcdefghijklmnopqrstuvwxyz0123456789`
}


const TEMPLATES: ChecklistTemplate[] = [
  {
    id: 'moving',
    name: 'Moving home',
    description: 'Paperwork to collect, update and keep when you change address.',
    languages: ['en', 'de'],
    items: [
      { id: 'lease', title: 'Lease or purchase contract', description: 'The signed rental agreement or the purchase deed.', rule: { kind: 'Contract' } },
      { id: 'deposit', title: 'Deposit receipt', description: 'Proof that the security deposit was paid.', rule: { text: 'deposit' } },
      { id: 'insurance', title: 'Home or contents insurance', description: 'Policy covering the new home and your belongings.', rule: { kind: 'Insurance policy|Insurance' } },
      { id: 'registration', title: 'Address registration', description: 'Confirmation that you registered the new address.', rule: { text: 'registration|change of address' } },
      { id: 'forwarding', title: 'Mail forwarding confirmation', description: 'Confirmation that the post office forwards your mail.', rule: { text: 'forwarding' } },
    ],
  },
  {
    id: 'taxes',
    name: 'Filing taxes',
    description: 'Gather what you need to file your annual tax return.',
    languages: ['en', 'de'],
    items: [
      { id: 'income', title: 'Income statements', description: 'Payslips, salary statements and other income documents.', rule: { text: 'payslip|salary|income' } },
      { id: 'donations', title: 'Donation receipts', description: 'Receipts for charitable gifts.', rule: { text: 'donation' } },
      { id: 'prior', title: 'Last year’s tax return', description: 'The previous return and assessment.', rule: { kind: 'Tax return' } },
    ],
  },
]

function mockProgress(c: Checklist) {
  const items = c.items ?? []
  c.progress = { done: items.filter((i) => i.complete).length, total: items.length }
}

/** Marks items complete from ticks, attachments or documents whose Kind or title matches the rule. */
function mockEvaluate(c: Checklist): Checklist {
  const docs = liveDocs()
  const kindName = (id: string | null) => db.documentTypes.find((k) => k.id === id)?.name.toLowerCase() ?? ''
  const matches = (r: ChecklistRule) => {
    if (!r.kind && !r.text) return []
    return docs.filter((d) => {
      if (r.kind && !r.kind.toLowerCase().split('|').includes(kindName(d.documentTypeId))) return false
      if (r.text && !r.text.toLowerCase().split('|').some((w) => d.title.toLowerCase().includes(w))) return false
      return true
    })
  }
  for (const it of c.items ?? []) {
    const m = matches(it.rule)
    it.matched = m.slice(0, 5).map((d) => ({ id: d.id, title: d.title }))
    it.matchedCount = m.length
    it.auto = m.length > 0 || it.attached.length > 0
    it.complete = it.done || it.auto
  }
  mockProgress(c)
  return c
}

/** Demo gaps built from the mock correspondents and kinds, created on first use. */
function seedGaps(): Gap[] {
  const now = new Date().toISOString()
  const [a, b, c] = db.correspondents
  const [k1, k2] = db.documentTypes
  const docs = liveDocs()
  const make = (i: number, g: Partial<Gap> & Pick<Gap, 'kind' | 'data'>): Gap => ({
    id: `gap-${i}`,
    title: '',
    summary: '',
    correspondentId: null,
    correspondent: '',
    kindId: null,
    kindName: '',
    cadence: '',
    periodLabel: '',
    expectedDate: null,
    status: 'open',
    state: 'open',
    snoozedUntil: null,
    firstSeenAt: now,
    lastSeenAt: now,
    resolvedAt: null,
    ...g,
  })
  return [
    make(1, {
      kind: 'period',
      correspondentId: a?.id ?? null,
      correspondent: a?.name ?? 'Chase',
      kindId: k1?.id ?? null,
      kindName: k1?.name ?? 'Statement',
      cadence: 'monthly',
      data: { kind: 'period', periods: ['2026-03'], year: 2026, present: 9, lastDocId: docs[0]?.id ?? '' },
    }),
    make(2, {
      kind: 'period',
      correspondentId: b?.id ?? null,
      correspondent: b?.name ?? 'Utility Co',
      kindId: k2?.id ?? null,
      kindName: k2?.name ?? 'Invoice',
      cadence: 'quarterly',
      data: { kind: 'period', periods: ['2026-04', '2026-10'], year: 2026, present: 6, lastDocId: docs[1]?.id ?? '' },
    }),
    make(3, {
      kind: 'renewal',
      correspondentId: c?.id ?? null,
      correspondent: c?.name ?? 'Allstate',
      kindName: 'Car insurance',
      expectedDate: '2026-11-30',
      data: { kind: 'renewal', periods: [], year: 2026, present: 2, expected: '2026-11-30', fieldName: 'Expiry date', lastDocId: docs[2]?.id ?? '' },
    }),
  ]
}

/** Mock endpoints for the smart extras (calendar feeds, key facts, ...). */
export function registerSmartRoutes(route: Route, deps: Deps) {
  const { json, bad, notFound, noContent } = deps
  const body = async (req: Request) => (await req.json().catch(() => ({}))) as Record<string, any>

  route('GET', '/calendar/feeds', () => json({ items: feeds }))
  route('POST', '/calendar/feeds', async (req) => {
    const b = await body(req)
    const token = secret()
    const feed: CalendarFeed = {
      id: `feed-${feeds.length + 1}-${token.slice(4, 8)}`,
      name: String(b.name || 'Crate'),
      prefix: token.slice(0, 6),
      filters: { ...emptyFilters(), ...(b.filters ?? {}) },
      createdAt: new Date().toISOString(),
      rotatedAt: null,
      lastUsedAt: null,
    }
    feeds.push(feed)
    return json({ ...feed, token, path: `/cal/${token}.ics` }, 201)
  })
  route('PATCH', '/calendar/feeds/:id', async (req, _url, params) => {
    const feed = feeds.find((f) => f.id === params[0])
    if (!feed) throw notFound('Calendar feed')
    const b = await body(req)
    feed.name = String(b.name || feed.name)
    feed.filters = { ...emptyFilters(), ...(b.filters ?? {}) }
    return json(feed)
  })
  route('POST', '/calendar/feeds/:id/rotate', (_req, _url, params) => {
    const feed = feeds.find((f) => f.id === params[0])
    if (!feed) throw notFound('Calendar feed')
    const token = secret()
    feed.prefix = token.slice(0, 6)
    feed.rotatedAt = new Date().toISOString()
    feed.lastUsedAt = null
    return json({ ...feed, token, path: `/cal/${token}.ics` })
  })
  route('DELETE', '/calendar/feeds/:id', (_req, _url, params) => {
    feeds = feeds.filter((f) => f.id !== params[0])
    return noContent()
  })

  const factsFor = (docId: string): DocumentFacts => {
    const doc = liveDocs().find((d) => d.id === docId)
    if (!doc) throw notFound('Document')
    const stored = summaries.get(docId)
    return {
      state: excludedFromAi(doc) ? 'excluded' : stored ? 'ready' : 'empty',
      summary: excludedFromAi(doc) ? '' : (stored?.summary ?? ''),
      facts: excludedFromAi(doc) ? [] : (stored?.facts ?? []),
      model: stored ? 'mock-llm' : '',
      generatedAt: stored?.at ?? null,
      canGenerate: !excludedFromAi(doc),
    }
  }
  route('GET', '/documents/:id/facts', (_req, _url, params) => json(factsFor(params[0] ?? '')))
  route('POST', '/documents/:id/facts/regenerate', (_req, _url, params) => {
    const docId = params[0] ?? ''
    const doc = liveDocs().find((d) => d.id === docId)
    if (!doc) throw notFound('Document')
    if (excludedFromAi(doc)) throw bad('document is excluded from AI')
    const first = doc.content.split(/(?<=[.!?])\s+/)[0] ?? doc.title
    summaries.set(docId, {
      summary: first.slice(0, 240),
      facts: [{ label: 'Title', value: doc.title }],
      at: new Date().toISOString(),
    })
    return json(factsFor(docId))
  })

  const extractionFor = (kindId: string): KindExtraction => {
    if (!db.documentTypes.some((k) => k.id === kindId)) throw notFound('Kind')
    return extractions.get(kindId) ?? { kindId, fields: [], prompt: '' }
  }
  route('GET', '/document-types/:id/extraction', (_req, _url, params) => json(extractionFor(params[0] ?? '')))
  route('PUT', '/document-types/:id/extraction', async (req, _url, params) => {
    const kindId = params[0] ?? ''
    extractionFor(kindId)
    const b = await body(req)
    const fields = ((b.fields ?? []) as ExtractionField[]).filter((f) => f.label?.trim() || f.key?.trim())
    const saved: KindExtraction = { kindId, fields, prompt: String(b.prompt ?? '').trim() }
    extractions.set(kindId, saved)
    return json(saved)
  })


  const findList = (id: string | undefined) => {
    const c = checklistList.find((x) => x.id === id)
    if (!c) throw notFound('Checklist')
    return c
  }
  // The mock people live in organize.ts; the list shows the assignee by id only here.
  const entityName = (_id: unknown) => ''
  const newItem = (c: Checklist, title: string, description = '', rule: ChecklistRule = {}): ChecklistItem => {
    counter++
    return {
      id: `ci-${counter}`,
      checklistId: c.id,
      position: (c.items?.length ?? 0) + 1,
      title,
      description,
      rule,
      done: false,
      doneAt: null,
      dueDate: null,
      complete: false,
      auto: false,
      matched: [],
      matchedCount: 0,
      attached: [],
    }
  }
  const findItem = (c: Checklist, id: string | undefined) => {
    const it = c.items?.find((x) => x.id === id)
    if (!it) throw notFound('Checklist item')
    return it
  }
  const view = (c: Checklist, withItems = true) => {
    mockEvaluate(c)
    return withItems ? c : { ...c, items: undefined }
  }
  route('GET', '/checklist-templates', () => json({ items: TEMPLATES }))
  route('GET', '/checklists', () => json({ items: checklistList.map((c) => view(c, false)) }))
  route('POST', '/checklists', async (req) => {
    const b = await body(req)
    const tpl = TEMPLATES.find((t) => t.id === b.templateId)
    if (b.templateId && !tpl) throw bad('unknown template')
    const name = String(b.name ?? '').trim() || tpl?.name || ''
    if (!name) throw bad('name is required')
    counter++
    const now = new Date().toISOString()
    const c: Checklist = {
      id: `cl-${counter}`,
      name,
      templateId: tpl?.id ?? '',
      description: tpl?.description ?? String(b.description ?? ''),
      entityId: b.entityId || null,
      entity: entityName(b.entityId),
      dueDate: b.dueDate || null,
      createdAt: now,
      updatedAt: now,
      progress: { done: 0, total: 0 },
      items: [],
    }
    for (const it of tpl?.items ?? []) c.items!.push(newItem(c, it.title, it.description, it.rule))
    checklistList.unshift(c)
    return json(view(c), 201)
  })
  route('GET', '/checklists/:id', (_req, _url, params) => json(view(findList(params[0]))))
  route('PATCH', '/checklists/:id', async (req, _url, params) => {
    const c = findList(params[0])
    const b = await body(req)
    if ('name' in b && String(b.name ?? '').trim()) c.name = String(b.name).trim()
    if ('description' in b) c.description = String(b.description ?? '')
    if ('entityId' in b) {
      c.entityId = b.entityId || null
      c.entity = entityName(b.entityId)
    }
    if ('dueDate' in b) c.dueDate = b.dueDate || null
    return json(view(c))
  })
  route('DELETE', '/checklists/:id', (_req, _url, params) => {
    findList(params[0])
    checklistList = checklistList.filter((c) => c.id !== params[0])
    return noContent()
  })
  route('POST', '/checklists/:id/items', async (req, _url, params) => {
    const c = findList(params[0])
    const b = await body(req)
    const title = String(b.title ?? '').trim()
    if (!title) throw bad('title is required')
    c.items!.push(newItem(c, title, String(b.description ?? ''), b.rule ?? {}))
    return json(view(c), 201)
  })
  route('PATCH', '/checklists/:id/items/:itemId', async (req, _url, params) => {
    const c = findList(params[0])
    const it = findItem(c, params[1])
    const b = await body(req)
    if (typeof b.title === 'string' && b.title.trim()) it.title = b.title.trim()
    if ('description' in b) it.description = String(b.description ?? '')
    if ('dueDate' in b) it.dueDate = b.dueDate || null
    if ('rule' in b) it.rule = b.rule ?? {}
    if ('done' in b) {
      it.done = !!b.done
      it.doneAt = it.done ? new Date().toISOString() : null
    }
    return json(view(c))
  })
  route('DELETE', '/checklists/:id/items/:itemId', (_req, _url, params) => {
    const c = findList(params[0])
    findItem(c, params[1])
    c.items = c.items!.filter((i) => i.id !== params[1])
    return json(view(c))
  })
  route('PUT', '/checklists/:id/items/:itemId/documents/:docId', (_req, _url, params) => {
    const c = findList(params[0])
    const it = findItem(c, params[1])
    const doc = liveDocs().find((d) => d.id === params[2])
    if (!doc) throw notFound('Document')
    if (!it.attached.some((d) => d.id === doc.id)) it.attached.push({ id: doc.id, title: doc.title })
    return json(view(c))
  })
  route('DELETE', '/checklists/:id/items/:itemId/documents/:docId', (_req, _url, params) => {
    const c = findList(params[0])
    const it = findItem(c, params[1])
    it.attached = it.attached.filter((d) => d.id !== params[2])
    return json(view(c))
  })


  route('GET', '/year-in-review/:year', (_req, _url, params) => {
    const year = Number(params[0])
    if (!Number.isInteger(year) || year < 1970) throw bad('pick a year between 1970 and next year')
    const docs = liveDocs().filter((d) => d.createdAt.startsWith(String(year)))
    const byMonth = Array<number>(12).fill(0)
    const senders = new Map<string, number>()
    const kinds = new Map<string, number>()
    const days = new Set<string>()
    for (const d of docs) {
      byMonth[Number(d.createdAt.slice(5, 7)) - 1]!++
      days.add(d.createdAt.slice(0, 10))
      const s = db.correspondents.find((c) => c.id === d.correspondentId)?.name
      const k = db.documentTypes.find((c) => c.id === d.documentTypeId)?.name
      if (s) senders.set(s, (senders.get(s) ?? 0) + 1)
      if (k) kinds.set(k, (kinds.get(k) ?? 0) + 1)
    }
    const top = (m: Map<string, number>) =>
      [...m].map(([name, count]) => ({ name, count })).sort((a, b) => b.count - a.count || a.name.localeCompare(b.name)).slice(0, 8)
    const max = Math.max(0, ...byMonth)
    let run = 0
    let best = 0
    let end = ''
    const sorted = [...days].sort()
    for (let i = 0; i < sorted.length; i++) {
      const prev = sorted[i - 1]
      run = prev && Date.parse(sorted[i]!) - Date.parse(prev) === 86_400_000 ? run + 1 : 1
      if (run > best) [best, end] = [run, sorted[i]!]
    }
    const review: YearReview = {
      year,
      documentsAdded: docs.length,
      byMonth,
      busiestMonth: max ? byMonth.indexOf(max) + 1 : 0,
      activeDays: days.size,
      longestStreak: best ? { days: best, from: new Date(Date.parse(end) - (best - 1) * 86_400_000).toISOString().slice(0, 10), to: end } : { days: 0 },
      topSenders: top(senders),
      topKinds: top(kinds),
      spend: null,
      gapsResolved: 0,
    }
    return json(review)
  })

  const allGaps = () => (gapList ??= seedGaps())
  const setGap = (id: string, state: GapState, until: string | null = null) => {
    const g = allGaps().find((x) => x.id === id)
    if (!g) throw notFound('Gap')
    g.status = g.state = state
    g.snoozedUntil = until
    g.resolvedAt = state === 'resolved' ? new Date().toISOString() : null
    return g
  }
  route('GET', '/gaps', (_req, url) => {
    const want = url.searchParams.get('status') || 'open'
    const all = allGaps()
    const counts = { open: 0, snoozed: 0, dismissed: 0, resolved: 0 }
    for (const g of all) counts[g.state]++
    return json({ items: all.filter((g) => want === 'all' || g.state === want), counts })
  })
  route('POST', '/gaps/scan', () => json({ found: allGaps().filter((g) => g.state === 'open').length, new: 0, reopened: 0, resolved: 0 }))
  route('POST', '/gaps/:id/dismiss', (_req, _url, params) => json(setGap(params[0] ?? '', 'dismissed')))
  route('POST', '/gaps/:id/reopen', (_req, _url, params) => json(setGap(params[0] ?? '', 'open')))
  route('POST', '/gaps/:id/snooze', async (req, _url, params) => {
    const b = await body(req)
    const days = Number(b.days) || 30
    return json(setGap(params[0] ?? '', 'snoozed', new Date(Date.now() + days * 86_400_000).toISOString()))
  })

  // Translations: a started job "runs" for a few polls, then becomes ready.
  const tr = new Map<string, { docId: string; language: string; polls: number; at: string }>()
  const trView = (t: { docId: string; language: string; polls: number; at: string }, withContent: boolean): Translation => {
    const doc = liveDocs().find((d) => d.id === t.docId)
    const ready = t.polls >= 3
    return {
      id: `tr-${t.docId}-${t.language}`,
      documentId: t.docId,
      language: t.language,
      ...(withContent && ready ? { content: (doc?.content ?? '').split('\n').map((l) => (l.trim() ? `[${t.language}] ${l}` : l)).join('\n') } : {}),
      status: ready ? 'ready' : 'running',
      progress: ready ? 100 : t.polls * 30,
      model: 'mock-llm',
      indexed: true,
      createdAt: t.at,
      updatedAt: t.at,
    }
  }
  const trDoc = (docId: string) => {
    const doc = liveDocs().find((d) => d.id === docId)
    if (!doc) throw notFound('Document')
    return doc
  }
  route('GET', '/documents/:id/translations', (_req, _url, params) => {
    const docId = params[0] ?? ''
    const doc = trDoc(docId)
    const mine = [...tr.values()].filter((t) => t.docId === docId)
    for (const t of mine) t.polls++
    return json({
      state: excludedFromAi(doc) ? 'excluded' : 'available',
      translations: mine.map((t) => trView(t, false)).sort((a, b) => a.language.localeCompare(b.language)),
    })
  })
  route('POST', '/documents/:id/translations', async (req, _url, params) => {
    const docId = params[0] ?? ''
    const doc = trDoc(docId)
    if (excludedFromAi(doc)) throw bad('document is excluded from AI')
    const language = String((await body(req)).language ?? '').trim()
    if (!/^[a-zA-Z]{2,3}(-[A-Za-z0-9]{2,8})?$/.test(language)) throw bad('language must be a code like de or pt-BR')
    const t = { docId, language, polls: 0, at: new Date().toISOString() }
    tr.set(`${docId}:${language}`, t)
    return json(trView(t, false), 202)
  })
  route('GET', '/documents/:id/translations/:lang', (_req, _url, params) => {
    const t = tr.get(`${params[0]}:${params[1]}`)
    if (!t) throw notFound('Translation')
    return json(trView(t, true))
  })
  route('DELETE', '/documents/:id/translations/:lang', (_req, _url, params) => {
    if (!tr.delete(`${params[0]}:${params[1]}`)) throw notFound('Translation')
    return noContent()
  })

  route('GET', '/documents/:id/versions/:version/text', (_req, _url, params) => {
    const doc = liveDocs().find((d) => d.id === params[0])
    if (!doc) throw notFound('Document')
    const version = Number(params[1])
    if (version !== 1) throw notFound('Version')
    return json({ version, available: true, text: doc.content })
  })

  // Starter packs: three small packs, applying marks them as applied.
  const packList = [
    { id: 'us', name: 'United States', description: 'Banking, federal and state taxes, insurance, vehicles and health.', country: 'US', kinds: ['Bank Statement', 'W-2', 'Tax Return', 'Insurance Policy', 'Medical Bill', 'Lease'], folders: ['Banking', 'Taxes/Federal', 'Taxes/State', 'Insurance', 'Health/Medical Bills'], fields: ['Amount', 'Due date', 'Expiry date', 'Policy number'], tags: ['Tax deductible', 'Needs action', 'Warranty'] },
    { id: 'uk', name: 'United Kingdom', description: 'HMRC, council tax, MOT, utilities, pensions and insurance.', country: 'GB', kinds: ['Bank Statement', 'P60', 'Council Tax Bill', 'MOT Certificate', 'Energy Bill'], folders: ['Banking', 'Tax/HMRC', 'Home/Utilities', 'Vehicles'], fields: ['Amount', 'Due date', 'Expiry date'], tags: ['Tax deductible', 'Needs action'] },
    { id: 'de', name: 'Deutschland', description: 'Steuer, Versicherungen, Miete, Rente und Fahrzeug.', country: 'DE', kinds: ['Kontoauszug', 'Steuerbescheid', 'Mietvertrag', 'Versicherungspolice'], folders: ['Bank & Konten', 'Steuern/Einkommensteuer', 'Versicherungen'], fields: ['Betrag', 'Fällig am', 'Gültig bis'], tags: ['Steuerlich absetzbar', 'Zu erledigen'] },
  ]
  const applied: string[] = []
  onResetDb.push(() => (applied.length = 0))
  const packView = (p: (typeof packList)[number]) => {
    const mark = (names: string[]) => names.map((name, i) => ({ name, exists: applied.includes(p.id) || (i === 0 && p.id === 'us' && names === p.tags) }))
    const folders = mark(p.folders), kinds = mark(p.kinds), fields = mark(p.fields), tags = mark(p.tags)
    const all = [...folders, ...kinds, ...fields, ...tags]
    return { id: p.id, name: p.name, description: p.description, country: p.country, folders, kinds, fields, tags, new: all.filter((i) => !i.exists).length, existing: all.filter((i) => i.exists).length }
  }
  route('GET', '/starter-packs', () => json({ items: packList.map(({ id, name, description, country }) => ({ id, name, description, country })), applied }))
  route('GET', '/starter-packs/:id/preview', (_req, _url, params) => {
    const p = packList.find((x) => x.id === params[0])
    if (!p) throw notFound('Starter pack')
    return json(packView(p))
  })
  route('GET', '/starter-set', () => json(applyStarterSet(false)))
  route('POST', '/starter-set', () => json(applyStarterSet(true)))

  route('POST', '/starter-packs/:id/apply', (_req, _url, params) => {
    const p = packList.find((x) => x.id === params[0])
    if (!p) throw notFound('Starter pack')
    const before = packView(p)
    if (!applied.includes(p.id)) applied.push(p.id)
    return json({ results: { kinds: { created: before.kinds.filter((i) => !i.exists).length, updated: 0, skipped: 0 }, tags: { created: before.tags.filter((i) => !i.exists).length, updated: 0, skipped: 0 } } })
  })

  // OCR engine routing.
  const ocr = { engines: ['ocrmypdf'], minConfidence: 0.5, remoteUrl: '', visionMaxPages: 6, remoteTokenSet: false }
  onResetDb.push(() => Object.assign(ocr, { engines: ['ocrmypdf'], minConfidence: 0.5, remoteUrl: '', visionMaxPages: 6, remoteTokenSet: false }))
  const ocrView = () => ({
    ...ocr,
    available: {
      ocrmypdf: { ok: true },
      vision: { ok: false, reason: 'AI is turned off' },
      remote: ocr.remoteUrl ? { ok: true } : { ok: false, reason: 'no endpoint address is set' },
    },
  })
  route('GET', '/ocr/engines', () => json(ocrView()))
  route('PUT', '/ocr/engines', async (req) => {
    const b = (await req.json()) as Partial<typeof ocr> & { remoteToken?: string }
    if (!b.engines?.length) throw bad('choose at least one OCR engine')
    if (b.engines.includes('remote') && !b.remoteUrl) throw bad('set the remote OCR endpoint address or remove that engine')
    ocr.engines = b.engines
    ocr.minConfidence = b.minConfidence ?? ocr.minConfidence
    ocr.remoteUrl = b.remoteUrl ?? ocr.remoteUrl
    ocr.visionMaxPages = b.visionMaxPages ?? ocr.visionMaxPages
    if (b.remoteToken !== undefined) ocr.remoteTokenSet = b.remoteToken !== ''
    return json(ocrView())
  })

  const voice = { baseUrl: '', model: '', language: '', hasKey: false }
  const voiceView = () => ({ ...voice, configured: !!voice.baseUrl && !!voice.model })
  route('GET', '/voice/settings', () => json(voiceView()))
  route('PUT', '/voice/settings', async (req) => {
    const b = (await req.json()) as typeof voice & { apiKey?: string }
    if (b.baseUrl && !/^https?:\/\//.test(b.baseUrl)) throw bad('the service address must start with http:// or https://')
    voice.baseUrl = b.baseUrl
    voice.model = b.model
    voice.language = b.language
    if (b.apiKey !== undefined) voice.hasKey = b.apiKey !== ''
    return json(voiceView())
  })

  // PII: a rough scan of the demo text with fake positions on page 1.
  const piiPatterns: [string, RegExp][] = [
    ['ssn', /\b\d{3}-\d{2}-\d{4}\b/g],
    ['card', /\b(?:\d{4}[ -]?){3}\d{4}\b/g],
    ['iban', /\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){3,7}\b/g],
    ['email', /[\w.+-]+@[\w-]+(?:\.[\w-]+)+/g],
  ]
  route('GET', '/documents/:id/pii', (_req, _url, params) => {
    const doc = liveDocs().find((d) => d.id === params[0])
    if (!doc) throw notFound('Document')
    const findings: unknown[] = []
    for (const [kind, re] of piiPatterns) {
      for (const m of doc.content.matchAll(re)) {
        const hint = m[0].replace(/\s|-/g, '')
        const preview = kind === 'email' ? `${m[0][0]}•••${m[0].slice(m[0].indexOf('@'))}` : `•••• ${hint.slice(-4)}`
        const n = findings.length
        findings.push({ kind, preview, page: 1, boxes: [{ x: 0.12, y: 0.18 + 0.07 * n, w: 0.4, h: 0.025 }] })
      }
    }
    return json({ mode: 'boxes', findings, redactable: true })
  })
  route('POST', '/documents/:id/redact', async (req, _url, params) => {
    const doc = liveDocs().find((d) => d.id === params[0])
    if (!doc) throw notFound('Document')
    const b = await body(req)
    if (b.confirm !== true) throw bad('redaction is permanent for the new version; confirm it first')
    if (!Array.isArray(b.regions) || b.regions.length === 0) throw bad('choose at least one area to redact')
    return json(doc)
  })
}

// Keep in sync with internal/smart/starter/home.json. Names stay English.
const STARTER_KINDS = [
  'Bill', 'Receipt', 'Invoice', 'Bank statement', 'Tax document', 'Insurance policy', 'Contract', 'Letter',
  'Medical record', 'ID document', 'Manual', 'Warranty', 'Payslip', 'Mortgage / loan', 'Vehicle document',
  'School document', 'Photo of document', 'Other',
]
const STARTER_TAGS: [string, string][] = [
  ['Important', '#ef4444'], ['To review', '#f97316'], ['Paid', '#22c55e'], ['Unpaid', '#eab308'],
  ['Tax', '#6366f1'], ['Medical', '#ec4899'], ['Insurance', '#14b8a6'], ['Home', '#0ea5e9'],
  ['Vehicle', '#84cc16'], ['Work', '#a855f7'], ['Personal', '#3b82f6'], ['Archived', '#64748b'],
  ['Reference', '#64748b'],
]

/** Adds missing kinds and tags. Existing names keep their color and settings. */
export function applyStarterSet(write: boolean) {
  const kinds = STARTER_KINDS.map((name) => {
    const hit = db.documentTypes.some((d) => d.name.toLowerCase() === name.toLowerCase())
    if (!hit && write) {
      db.documentTypes.push({ id: slugId('dt', name, (id) => db.documentTypes.some((d) => d.id === id)), name })
    }
    return { name, exists: hit }
  })
  const tags = STARTER_TAGS.map(([name, color]) => {
    const hit = db.tags.some((t) => t.name.toLowerCase() === name.toLowerCase())
    if (!hit && write) {
      db.tags.push({ id: slugId('tag', name, (id) => db.tags.some((t) => t.id === id)), name, color, parentId: null })
    }
    return { name, exists: hit }
  })
  const kindsAdded = kinds.filter((k) => !k.exists).length
  const tagsAdded = tags.filter((t) => !t.exists).length
  return {
    id: 'home',
    name: 'Common documents',
    description: 'Kinds and tags a home archive usually needs. Names stay in English because search uses them.',
    kinds,
    tags,
    kindsAdded,
    tagsAdded,
    present: kinds.length + tags.length - kindsAdded - tagsAdded,
    added: kindsAdded + tagsAdded,
  }
}
