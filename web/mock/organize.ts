import type {
  DocPage,
  Document,
  FieldDefinition,
  JobInfo,
  KindField,
  Entity,
  EntityType,
  Relation,
  RelationType,
  SavedView,
} from '../src/api/types'
import { decodeField, matchField } from '../src/lib/field-query'
import { correspondentName, db, liveDocs, onDocument, TODAY, type DocRecord } from './db'
import { generateThumbnail } from './thumb'

interface Rel {
  id: string
  type: RelationType
  fromId: string
  toId: string
  createdAt: string
}

interface State {
  fields: FieldDefinition[]
  kindFields: Record<string, KindField[]>
  people: Entity[]
  peopleOf: Record<string, string[]>
  values: Record<string, Record<string, unknown>>
  review: Record<string, boolean | undefined>
  relations: Rel[]
  duplicateOf: Record<string, string>
  pages: Record<string, DocPage[]>
  views: SavedView[]
  jobs: JobInfo[]
  passwords: string[]
  toOf: Record<string, string | null>
}

let state: State | null = null
let bound: typeof db | null = null
const today = new Date(`${TODAY}T12:00:00Z`)

function docByTitle(part: string) {
  return db.docs.find((d) => d.title.includes(part) && !d.deletedAt)
}

function seed(): State {
  const due: FieldDefinition = {
    id: 'fld_due',
    name: 'Due date',
    key: 'due_date',
    type: 'date',
    kindIds: ['dt_invoice'],
    createdAt: `${TODAY}T00:00:00.000Z`,
  }
  const amount: FieldDefinition = {
    id: 'fld_amount',
    name: 'Amount',
    key: 'amount',
    type: 'money',
    options: { currency: 'USD' },
    kindIds: ['dt_invoice'],
    createdAt: `${TODAY}T00:00:00.000Z`,
  }
  const policy: FieldDefinition = {
    id: 'fld_policy',
    name: 'Policy number',
    key: 'policy_number',
    type: 'text',
    kindIds: ['dt_insurance_policy'],
    createdAt: `${TODAY}T00:00:00.000Z`,
  }
  const values: Record<string, Record<string, unknown>> = {}
  for (const d of db.docs) {
    if (d.documentTypeId !== 'dt_invoice' || d.title.includes('Oil change')) continue
    values[d.id] = {
      fld_due: d.documentDate && d.documentDate < TODAY ? '2026-12-20' : (d.documentDate ?? '2026-12-20'),
      fld_amount: { amount: 40 + (d.title.length % 20) * 10, currency: 'USD' },
    }
  }
  const people: Entity[] = [
    { id: 'per_alex', name: 'Alex', type: 'person', color: '#6366f1', relationship: 'self', documentCount: 0, createdAt: `${TODAY}T00:00:00.000Z` },
    { id: 'per_sam', name: 'Sam', type: 'person', color: '#22c55e', relationship: 'child', documentCount: 0, createdAt: `${TODAY}T00:00:00.000Z` },
    { id: 'per_miso', name: 'Miso', type: 'pet', color: '#f97316', relationship: 'cat', documentCount: 0, createdAt: `${TODAY}T00:00:00.000Z` },
    { id: 'per_golf', name: 'Golf', type: 'vehicle', color: '#3b82f6', relationship: '', documentCount: 0, createdAt: `${TODAY}T00:00:00.000Z` },
  ]
  const peopleOf: Record<string, string[]> = {}
  for (const d of db.docs) {
    if (d.tagIds.includes('tag_kids')) peopleOf[d.id] = ['per_sam']
    if (/vet|pet/i.test(d.title)) peopleOf[d.id] = [...(peopleOf[d.id] ?? []), 'per_miso']
    if (/auto|car|oil change/i.test(d.title)) peopleOf[d.id] = [...(peopleOf[d.id] ?? []), 'per_golf', 'per_alex']
  }
  const newer = docByTitle('Auto policy declarations 2026')
  const older = docByTitle('Auto policy declarations 2025')
  const relations: Rel[] = []
  if (newer && older) {
    relations.push({ id: 'rel_1', type: 'supersedes', fromId: newer.id, toId: older.id, createdAt: `${TODAY}T00:00:00.000Z` })
  }
  const renewal = docByTitle('Homeowners policy renewal')
  const home = docByTitle('Homeowners policy declarations')
  if (renewal && home) {
    relations.push({ id: 'rel_2', type: 'related', fromId: renewal.id, toId: home.id, createdAt: `${TODAY}T00:00:00.000Z` })
  }
  const dup = docByTitle('IKEA receipt')
  const original = docByTitle('IKEA bookshelf')
  const duplicateOf: Record<string, string> = {}
  if (dup && original && dup.id !== original.id) duplicateOf[dup.id] = original.id

  const reviewDoc = db.docs.find((d) => d.status === 'ready' && !d.deletedAt && d.mimeType === 'application/pdf' && !d.folderId && d.tagIds.length === 0)
  if (reviewDoc && (reviewDoc.pageCount ?? 0) < 4) reviewDoc.pageCount = 4

  const pages: Record<string, DocPage[]> = {}
  for (const d of db.docs) {
    const n = d.pageCount ?? 0
    if (n < 1) continue
    pages[d.id] = Array.from({ length: n }, (_, i) => ({
      number: i + 1,
      rotation: 0,
      blank: n >= 3 && i === 1,
      textLength: i === 1 && n >= 3 ? 0 : 400,
      hasThumbnail: true,
    }))
  }

  const heic = db.docs.find((d) => d.originalFilename.toLowerCase().endsWith('.heic'))
  const jobs: JobInfo[] = heic
    ? [
        {
          id: 'job_heic',
          type: 'process',
          status: 'failed',
          documentId: heic.id,
          documentTitle: heic.title,
          attempts: 3,
          maxAttempts: 3,
          priority: 0,
          lastError: heic.error,
          runAt: `${TODAY}T09:00:00.000Z`,
          createdAt: `${TODAY}T09:00:00.000Z`,
          updatedAt: `${TODAY}T09:05:00.000Z`,
        },
      ]
    : []

  return {
    fields: [due, amount, policy],
    kindFields: {
      dt_invoice: [
        { fieldId: 'fld_due', required: true, position: 0 },
        { fieldId: 'fld_amount', required: false, position: 1 },
      ],
      dt_insurance_policy: [{ fieldId: 'fld_policy', required: true, position: 0 }],
    },
    people,
    peopleOf,
    values,
    review: {},
    relations,
    duplicateOf,
    pages,
    views: [
      {
        id: 'view_topay',
        name: 'To pay',
        query: 'tag=tag_to_pay',
        view: 'list',
        icon: 'bookmark',
        showInSidebar: true,
        pinToDashboard: true,
        position: 0,
      },
      {
        id: 'view_due',
        name: 'Due soon',
        query: 'field=due_date:lte:+30d',
        view: 'list',
        icon: 'calendar',
        showInSidebar: true,
        pinToDashboard: true,
        position: 1,
      },
    ],
    jobs,
    passwords: ['statement'],
    toOf: {},
  }
}

function useState() {
  if (!state || bound !== db) {
    bound = db
    state = seed()
  }
  return state
}

function needsReview(d: DocRecord, s: State) {
  if (d.id in s.review && s.review[d.id] !== undefined) return !!s.review[d.id]
  return d.status === 'ready' && d.folderId === null && d.tagIds.length === 0 && !d.deletedAt
}

function supersededBy(id: string, s: State) {
  return s.relations.find((r) => r.type === 'supersedes' && r.toId === id)?.fromId ?? null
}

function missing(d: DocRecord, s: State) {
  if (!d.documentTypeId) return []
  const template = s.kindFields[d.documentTypeId] ?? []
  const values = s.values[d.id] ?? {}
  return template.filter((f) => f.required && (values[f.fieldId] === undefined || values[f.fieldId] === null || values[f.fieldId] === '')).map((f) => f.fieldId)
}

function valueFor(d: DocRecord, key: string, s: State) {
  const field = s.fields.find((f) => f.key === key || f.id === key)
  if (!field) return undefined
  return s.values[d.id]?.[field.id]
}

export function enrichDocument(record: DocRecord, doc: Document): Document {
  const s = useState()
  return {
    ...doc,
    needsReview: needsReview(record, s),
    entityIds: s.peopleOf[record.id] ?? [],
    personIds: s.peopleOf[record.id] ?? [],
    fields: { ...(s.values[record.id] ?? {}) },
    missingFields: missing(record, s),
    possibleDuplicateOf: s.duplicateOf[record.id] ?? null,
    supersededBy: supersededBy(record.id, s),
    toEntityId: s.toOf[record.id] ?? null,
    currentVersion: 1,
  }
}

onDocument(enrichDocument)

function flag(q: URLSearchParams, key: string) {
  const v = q.get(key)
  return v === 'true' || v === '1'
}

export class OrganizeError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message)
    this.name = 'OrganizeError'
  }
}

/** Id or case-insensitive name. An unknown name is an error, not an empty list. */
export function resolveEntityRef(ref: string): string {
  const people = useState().people
  if (people.some((p) => p.id === ref)) return ref
  const named = people.filter((p) => p.name.toLowerCase() === ref.toLowerCase())
  const match = named[0]
  if (named.length === 1 && match) return match.id
  throw new OrganizeError(400, 'invalid_reference', `unknown entity "${ref}"`)
}

export function setDocumentEntities(docId: string, ids: string[]) {
  useState().peopleOf[docId] = [...new Set(ids)]
}

export function applyOrganizeFilters(docs: DocRecord[], q: URLSearchParams): DocRecord[] {
  const s = useState()
  let out = docs
  const entities = [...q.getAll('entity'), ...q.getAll('entityId'), ...q.getAll('person'), ...q.getAll('personId')]
    .flatMap((v) => v.split(','))
    .map((v) => v.trim())
    .filter(Boolean)
    .map(resolveEntityRef)
  for (const id of entities) out = out.filter((d) => (s.peopleOf[d.id] ?? []).includes(id))
  const from = q.get('dateFrom') || q.get('after')
  const until = q.get('dateTo') || q.get('before')
  if (from || until) {
    out = out.filter((d) => {
      const day = (d.documentDate ?? d.createdAt).slice(0, 10)
      return (!from || day >= from) && (!until || day <= until)
    })
  }
  const to = q.get('toEntityId') || q.get('to')
  if (to) out = out.filter((d) => s.toOf[d.id] === to)
  if (flag(q, 'needsReview')) out = out.filter((d) => needsReview(d, s))
  if (flag(q, 'review')) out = out.filter((d) => needsReview(d, s) || (d.folderId === null && d.tagIds.length === 0))
  if (flag(q, 'missingFields')) out = out.filter((d) => missing(d, s).length > 0)
  if (flag(q, 'hideSuperseded')) out = out.filter((d) => !supersededBy(d.id, s))
  if (flag(q, 'duplicates')) out = out.filter((d) => !!s.duplicateOf[d.id])
  const raw = [...q.getAll('field')]
  for (const [key, value] of q.entries()) {
    if (key.startsWith('field.') && key !== 'field') raw.push(`${key.slice('field.'.length)}:${value}`)
  }
  for (const item of raw) {
    const cond = decodeField(item)
    if (!cond) continue
    out = out.filter((d) => matchField(valueFor(d, cond.field, s), cond, today))
  }
  return out
}

export function fieldSorted(docs: DocRecord[], sort: string): DocRecord[] | null {
  const desc = sort.startsWith('-')
  const key = desc ? sort.slice(1) : sort
  if (!key.startsWith('field.')) return null
  const field = key.slice('field.'.length)
  const s = useState()
  return [...docs].sort((a, b) => {
    const av = valueFor(a, field, s)
    const bv = valueFor(b, field, s)
    const as = av == null ? '' : typeof av === 'object' ? JSON.stringify(av) : String(av)
    const bs = bv == null ? '' : typeof bv === 'object' ? JSON.stringify(bv) : String(bv)
    const c = as.localeCompare(bs)
    return desc ? -c : c
  })
}

export function reviewCount() {
  const s = useState()
  return liveDocs().filter((d) => needsReview(d, s)).length
}

export function patchOrganize(d: DocRecord, body: Record<string, unknown>): string | null {
  const s = useState()
  if ('needsReview' in body) {
    if (typeof body.needsReview !== 'boolean') return 'needsReview must be a boolean'
    s.review[d.id] = body.needsReview
  }
  for (const key of ['personIds', 'entityIds']) {
    if (!(key in body)) continue
    const ids = body[key]
    if (!Array.isArray(ids) || ids.some((id) => typeof id !== 'string')) return `${key} must be an array of strings`
    s.peopleOf[d.id] = [...new Set(ids as string[])]
  }
  if ('toEntityId' in body) {
    const v = body.toEntityId
    if (v !== null && typeof v !== 'string') return 'toEntityId must be a string'
    if (typeof v === 'string' && v && !s.people.some((p) => p.id === v)) return `unknown entity "${v}"`
    s.toOf[d.id] = (v as string | null) || null
    if (typeof v === 'string' && v) {
      const cur = s.peopleOf[d.id] ?? []
      if (!cur.includes(v)) s.peopleOf[d.id] = [...cur, v]
    }
  }
  if ('fields' in body) {
    if (!body.fields || typeof body.fields !== 'object' || Array.isArray(body.fields)) return 'fields must be an object'
    const cur = { ...(s.values[d.id] ?? {}) }
    for (const [key, value] of Object.entries(body.fields as Record<string, unknown>)) {
      const field = s.fields.find((f) => f.id === key || f.key === key)
      if (!field) return `unknown field ${key}`
      if (value === null) delete cur[field.id]
      else cur[field.id] = value
    }
    s.values[d.id] = cur
  }
  return null
}

function json(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store' },
  })
}
function noContent() {
  return new Response(null, { status: 204 })
}
function error(status: number, code: string, message: string) {
  return json({ error: { code, message } }, status)
}

function requireUser() {
  if (!db.session) return error(401, 'unauthorized', 'Authentication required')
  return null
}

function docOrNull(id: string) {
  return db.docs.find((d) => d.id === id && !d.deletedAt) ?? null
}

async function read(req: Request) {
  try {
    return (await req.json()) as Record<string, unknown>
  } catch {
    return {}
  }
}

function relationsFor(id: string, s: State): Relation[] {
  const out: Relation[] = []
  for (const rel of s.relations) {
    const otherId = rel.fromId === id ? rel.toId : rel.toId === id ? rel.fromId : ''
    if (!otherId) continue
    const other = docOrNull(otherId)
    if (!other) continue
    const { kind: _k, content: _c, deletedAt: _d, bytes: _b, ...doc } = other
    out.push({
      id: rel.id,
      type: rel.type,
      direction: rel.fromId === id ? 'outgoing' : 'incoming',
      document: { ...doc, tagIds: [...other.tagIds] } as Document,
      createdAt: rel.createdAt,
    })
  }
  return out
}

export async function tryOrganize(req: Request, url: URL, path: string): Promise<Response | null> {
  const s = useState()
  const denied = requireUser()
  const m = path.match(/^\/documents\/([^/]+)\/pages(?:\/(\d+)\/thumbnail)?$/)
  if (m && req.method === 'GET' && m[2]) {
    if (denied) return denied
    const d = docOrNull(decodeURIComponent(m[1]!))
    if (!d) return error(404, 'not_found', 'Document not found')
    const page = s.pages[d.id]?.find((p) => p.number === Number(m[2]))
    if (page?.blank) {
      const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 110"><rect width="80" height="110" fill="#fafafa" stroke="#d4d4d8"/></svg>`
      return new Response(svg, { headers: { 'Content-Type': 'image/svg+xml' } })
    }
    const svg = generateThumbnail({
      id: d.id,
      title: d.title,
      kind: d.kind,
      mimeType: d.mimeType,
      correspondentId: d.correspondentId,
      correspondent: correspondentName(d.correspondentId),
    })
    return new Response(svg, { headers: { 'Content-Type': 'image/svg+xml' } })
  }
  if (m && req.method === 'GET') {
    if (denied) return denied
    const d = docOrNull(decodeURIComponent(m[1]!))
    if (!d) return error(404, 'not_found', 'Document not found')
    return json({ items: s.pages[d.id] ?? [] })
  }
  if (m && req.method === 'POST') {
    if (denied) return denied
    const d = docOrNull(decodeURIComponent(m[1]!))
    if (!d) return error(404, 'not_found', 'Document not found')
    const body = await read(req)
    const edits = Array.isArray(body.pages) ? (body.pages as { source?: number; rotate?: number }[]) : []
    if (edits.length) {
      s.pages[d.id] = edits.map((edit, i) => ({
        number: i + 1,
        rotation: edit.rotate ?? 0,
        blank: false,
        textLength: 100,
        hasThumbnail: true,
      }))
      d.pageCount = edits.length
    }
    return json({ items: [present(d)] })
  }

  const ver = path.match(/^\/documents\/([^/]+)\/versions(?:\/(\d+)\/restore)?$/)
  if (ver && req.method === 'GET') {
    if (denied) return denied
    const d = docOrNull(decodeURIComponent(ver[1]!))
    if (!d) return error(404, 'not_found', 'Document not found')
    return json({
      items: [
        {
          id: `ver_${d.id}`,
          documentId: d.id,
          version: 1,
          mimeType: d.mimeType,
          size: d.size,
          pageCount: d.pageCount,
          reason: 'original',
          createdAt: d.createdAt,
          current: true,
        },
      ],
    })
  }
  if (ver && req.method === 'POST') {
    if (denied) return denied
    const d = docOrNull(decodeURIComponent(ver[1]!))
    if (!d) return error(404, 'not_found', 'Document not found')
    return json(present(d))
  }

  const rel = path.match(/^\/documents\/([^/]+)\/relations(?:\/([^/]+))?$/)
  if (rel && req.method === 'GET') {
    if (denied) return denied
    const id = decodeURIComponent(rel[1]!)
    if (!docOrNull(id)) return error(404, 'not_found', 'Document not found')
    return json({ items: relationsFor(id, s) })
  }
  if (rel && req.method === 'POST') {
    if (denied) return denied
    const id = decodeURIComponent(rel[1]!)
    const body = await read(req)
    const other = String(body.documentId ?? '')
    const type = String(body.type ?? '') as RelationType
    if (!docOrNull(id) || !docOrNull(other)) return error(400, 'bad_request', 'unknown document')
    if (!['pays', 'supersedes', 'attachment-of', 'related'].includes(type)) return error(400, 'bad_request', 'unknown relation type')
    const row: Rel = { id: `rel_${++db.seq.id}`, type, fromId: id, toId: other, createdAt: new Date().toISOString() }
    s.relations.push(row)
    return json({ id: row.id }, 201)
  }
  if (rel && req.method === 'DELETE' && rel[2]) {
    if (denied) return denied
    s.relations = s.relations.filter((r) => r.id !== decodeURIComponent(rel[2]!))
    return noContent()
  }

  const ignore = path.match(/^\/documents\/([^/]+)\/duplicates\/ignore$/)
  if (ignore && req.method === 'POST') {
    if (denied) return denied
    delete s.duplicateOf[decodeURIComponent(ignore[1]!)]
    return noContent()
  }

  if (path === '/documents/merge' && req.method === 'POST') {
    if (denied) return denied
    const body = await read(req)
    const ids = Array.isArray(body.ids) ? (body.ids as string[]) : []
    const first = ids[0] ? docOrNull(ids[0]) : null
    if (!first) return error(400, 'bad_request', 'ids are required')
    for (const id of ids.slice(1)) {
      const other = docOrNull(id)
      if (other) other.deletedAt = new Date().toISOString()
    }
    return json(present(first))
  }

  if (path === '/fields' && req.method === 'GET') {
    if (denied) return denied
    return json({ items: s.fields })
  }
  if (path === '/fields' && req.method === 'POST') {
    if (denied) return denied
    const body = await read(req)
    const name = String(body.name ?? '').trim()
    if (!name) return error(400, 'bad_request', 'name is required')
    const slug = name.toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_|_$/g, '')
    const key = String(body.key ?? (slug || 'field'))
    const field: FieldDefinition = {
      id: `fld_${++db.seq.id}`,
      name,
      key,
      type: (body.type as FieldDefinition['type']) || 'text',
      createdAt: new Date().toISOString(),
    }
    s.fields.push(field)
    return json(field, 201)
  }
  const field = path.match(/^\/fields\/([^/]+)$/)
  if (field && req.method === 'DELETE') {
    if (denied) return denied
    s.fields = s.fields.filter((f) => f.id !== decodeURIComponent(field[1]!))
    return noContent()
  }

  const kind = path.match(/^\/document-types\/([^/]+)\/fields$/)
  if (kind && req.method === 'GET') {
    if (denied) return denied
    return json({ items: s.kindFields[decodeURIComponent(kind[1]!)] ?? [] })
  }
  if (kind && req.method === 'PUT') {
    if (denied) return denied
    const body = await read(req)
    const list = Array.isArray(body.fields) ? (body.fields as KindField[]) : []
    s.kindFields[decodeURIComponent(kind[1]!)] = list.map((f, i) => ({ fieldId: f.fieldId, required: !!f.required, position: i }))
    return json({ items: s.kindFields[decodeURIComponent(kind[1]!)] })
  }

  if (path === '/people' || path.startsWith('/people/')) path = `/entities${path.slice('/people'.length)}`
  if (path === '/entities' && req.method === 'GET') {
    if (denied) return denied
    for (const person of s.people) {
      person.documentCount = Object.values(s.peopleOf).filter((ids) => ids.includes(person.id)).length
    }
    return json({ items: s.people })
  }
  if (path === '/entities' && req.method === 'POST') {
    if (denied) return denied
    const body = await read(req)
    const name = String(body.name ?? '').trim()
    if (!name) return error(400, 'bad_request', 'name is required')
    const type = String(body.type ?? 'person') as EntityType
    if (!ENTITY_TYPES.includes(type)) return error(400, 'bad_request', 'unknown entity type')
    if (s.people.some((p) => p.name.toLowerCase() === name.toLowerCase())) return error(409, 'conflict', 'an entity with that name already exists')
    const person: Entity = {
      id: `per_${++db.seq.id}`,
      name,
      type,
      color: String(body.color ?? '#6366f1'),
      relationship: String(body.relationship ?? ''),
      documentCount: 0,
      createdAt: new Date().toISOString(),
    }
    s.people.push(person)
    return json(person, 201)
  }
  const person = path.match(/^\/entities\/([^/]+)$/)
  if (person && req.method === 'PATCH') {
    if (denied) return denied
    const found = s.people.find((p) => p.id === decodeURIComponent(person[1]!))
    if (!found) return error(404, 'not_found', 'entity not found')
    const body = await read(req)
    if (body.type !== undefined) {
      if (!ENTITY_TYPES.includes(body.type as EntityType)) return error(400, 'bad_request', 'unknown entity type')
      found.type = body.type as EntityType
    }
    if (typeof body.name === 'string' && body.name.trim()) found.name = body.name.trim()
    if (typeof body.color === 'string') found.color = body.color
    if (typeof body.relationship === 'string') found.relationship = body.relationship
    return json(found)
  }
  if (person && req.method === 'DELETE') {
    if (denied) return denied
    const id = decodeURIComponent(person[1]!)
    s.people = s.people.filter((p) => p.id !== id)
    return noContent()
  }

  if (path === '/saved-views' && req.method === 'GET') {
    if (denied) return denied
    const items = s.views.map((view) => ({ ...view, count: countQuery(view.query) }))
    return json({ items })
  }
  if (path === '/saved-views' && req.method === 'POST') {
    if (denied) return denied
    const body = await read(req)
    const view: SavedView = {
      id: `view_${++db.seq.id}`,
      name: String(body.name ?? 'View'),
      query: String(body.query ?? ''),
      view: String(body.view ?? 'list'),
      icon: String(body.icon ?? ''),
      showInSidebar: !!body.showInSidebar,
      pinToDashboard: !!body.pinToDashboard,
      position: s.views.length,
    }
    s.views.push(view)
    return json(view, 201)
  }

  if (path === '/duplicates' && req.method === 'GET') {
    if (denied) return denied
    const items = Object.entries(s.duplicateOf).flatMap(([id, other]) => {
      const document = docOrNull(id)
      const of = docOrNull(other)
      if (!document) return []
      return [{ document: present(document), of: of ? present(of) : null }]
    })
    return json({ items, nextCursor: null, total: items.length })
  }

  if (path === '/jobs/recover' && req.method === 'POST') {
    if (denied) return denied
    if (db.session?.role !== 'admin') return error(403, 'forbidden', 'Only an administrator can do that')
    let requeued = 0
    for (const d of db.docs) {
      if (d.deletedAt || (d.status !== 'pending' && d.status !== 'processing')) continue
      d.status = 'pending'
      d.error = null
      requeued++
    }
    return json({ requeued })
  }
  if (path === '/jobs' && req.method === 'GET') {
    if (denied) return denied
    if (db.session?.role !== 'admin') return error(403, 'forbidden', 'Only an administrator can do that')
    const status = url.searchParams.get('status')
    const items = s.jobs.filter((j) => !status || j.status === status)
    return json({ items, total: items.length })
  }
  const job = path.match(/^\/jobs\/([^/]+)(?:\/(retry))?$/)
  if (job && req.method === 'POST' && job[2] === 'retry') {
    if (denied) return denied
    const row = s.jobs.find((j) => j.id === decodeURIComponent(job[1]!))
    if (!row) return error(404, 'not_found', 'Job not found')
    row.status = 'pending'
    row.attempts = 0
    row.lastError = null
    return json(row)
  }
  if (job && req.method === 'DELETE') {
    if (denied) return denied
    const id = decodeURIComponent(job[1]!)
    const row = s.jobs.find((j) => j.id === id)
    if (row?.status === 'running') return error(400, 'bad_request', 'cannot delete a running job')
    s.jobs = s.jobs.filter((j) => j.id !== id)
    return noContent()
  }
  if (job && req.method === 'PATCH') {
    if (denied) return denied
    const row = s.jobs.find((j) => j.id === decodeURIComponent(job[1]!))
    if (!row) return error(404, 'not_found', 'Job not found')
    const body = await read(req)
    if (typeof body.priority === 'number') row.priority = body.priority
    return json(row)
  }

  if (path === '/settings/pdf-passwords' && (req.method === 'GET' || req.method === 'PUT')) {
    if (denied) return denied
    if (db.session?.role !== 'admin') return error(403, 'forbidden', 'Only an administrator can do that')
    if (req.method === 'PUT') {
      const body = await read(req)
      s.passwords = Array.isArray(body.passwords) ? body.passwords.filter((p): p is string => typeof p === 'string') : []
    }
    return json({ passwords: s.passwords })
  }
  if (path === '/settings/export' && req.method === 'GET') {
    if (denied) return denied
    if (db.session?.role !== 'admin') return error(403, 'forbidden', 'Only an administrator can do that')
    return json({
      format: 'crate-config',
      version: 1,
      exportedAt: new Date().toISOString(),
      sections: { fields: s.fields, people: s.people, savedViews: s.views },
    })
  }
  if (path === '/settings/import' && req.method === 'POST') {
    if (denied) return denied
    if (db.session?.role !== 'admin') return error(403, 'forbidden', 'Only an administrator can do that')
    return json({ results: { fields: { created: 0, updated: 0, skipped: 0 } } })
  }
  return null
}

function present(d: DocRecord): Document {
  const { kind: _k, content: _c, deletedAt: _d, bytes: _b, ...doc } = d
  return enrichDocument(d, { ...doc, tagIds: [...d.tagIds] })
}

function countQuery(query: string) {
  const q = new URLSearchParams(query.replace(/^\?/, ''))
  try {
    return applyOrganizeFilters(liveDocs(), q).length
  } catch (err) {
    if (err instanceof OrganizeError) return 0
    throw err
  }
}

const ENTITY_TYPES: EntityType[] = ['person', 'pet', 'vehicle', 'property', 'organization', 'other']

/** Bulk entity changes for /documents/bulk. */
export function bulkEntities(ids: string[], action: 'addEntities' | 'removeEntities' | 'setEntities', entityIds: string[]) {
  const s = useState()
  for (const id of ids) {
    const cur = s.peopleOf[id] ?? []
    s.peopleOf[id] =
      action === 'setEntities'
        ? [...new Set(entityIds)]
        : action === 'addEntities'
          ? [...new Set([...cur, ...entityIds])]
          : cur.filter((x) => !entityIds.includes(x))
  }
}
