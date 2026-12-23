import { createHash } from 'node:crypto'
import type {
  ApiToken,
  BulkAction,
  DocumentSort,
  DocumentStatus,
  JobStage,
  Stats,
  SystemStatus,
  UploadedDocument,
  User,
} from '../src/api/types'
import { accentHsl, hslToRgb } from './color'
import { generateContent, type Kind } from './content'
import {
  correspondentName,
  db,
  folderPath,
  folderSubtree,
  liveDocs,
  PALETTE,
  slugId,
  toCorrespondent,
  toDocument,
  toDocumentType,
  toFolder,
  toTag,
  TODAY,
  VERSION,
  type DocRecord,
  type NamedRecord,
} from './db'
import { emitDocument, emitJob } from './events'
import { generatePdf } from './pdf'
import { hashStr, int, mulberry32 } from './rand'
import { registerAutomationRoutes } from './automations'
import { registerSourceRoutes } from './sources'
import { registerCaptureRoutes } from './capture'
import { registerGraphRoutes } from './graph'
import { registerAIRoutes } from './ai'
import { applyStarterSet, registerSmartRoutes } from './smart'
import { registerReliabilityRoutes } from './reliability'
import { registerAccessRoutes } from './access'
import { registerSSORoutes } from './sso'
import { OrganizeError, applyOrganizeFilters, bulkEntities, fieldSorted, patchOrganize, resolveEntityRef, reviewCount, setDocumentEntities, tryOrganize } from './organize'
import { search } from './search'
import { generateThumbnail } from './thumb'

export const mockConfig = {
  /** Delay range between simulated processing stages, in ms. */
  stageDelay: [600, 900] as [number, number],
}

class HttpError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message)
  }
}

const bad = (message: string) => new HttpError(400, 'bad_request', message)
const notFound = (what = 'Resource') => new HttpError(404, 'not_found', `${what} not found`)
const conflict = (message: string) => new HttpError(409, 'conflict', message)
const forbidden = (message = 'Only an administrator can do that') => new HttpError(403, 'forbidden', message)

function json(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store' },
  })
}

function errorResponse(status: number, code: string, message: string): Response {
  return json({ error: { code, message } }, status)
}

function noContent(): Response {
  return new Response(null, { status: 204 })
}

function arrayBuffer(bytes: Uint8Array): ArrayBuffer {
  return bytes.slice().buffer as ArrayBuffer
}

function contentDisposition(type: 'inline' | 'attachment', filename: string): string {
  const fallback = filename.replace(/[^\x20-\x7e]|["\\]/g, '_')
  return `${type}; filename="${fallback}"; filename*=UTF-8''${encodeURIComponent(filename)}`
}

async function readJson(req: Request): Promise<Record<string, unknown>> {
  const text = await req.text()
  if (!text) return {}
  try {
    const data: unknown = JSON.parse(text)
    if (data && typeof data === 'object' && !Array.isArray(data)) return data as Record<string, unknown>
  } catch {
    // fall through
  }
  throw bad('Request body must be a JSON object')
}

const now = () => new Date().toISOString()

function has(body: Record<string, unknown>, key: string): boolean {
  return Object.prototype.hasOwnProperty.call(body, key)
}

function str(body: Record<string, unknown>, key: string): string | undefined {
  const v = body[key]
  if (v === undefined) return undefined
  if (typeof v !== 'string') throw bad(`${key} must be a string`)
  return v
}

function requireName(body: Record<string, unknown>): string {
  const name = str(body, 'name')?.trim()
  if (!name) throw bad('name is required')
  return name
}

/** Validates a nullable reference field; returns undefined when the key is absent. */
function refField(body: Record<string, unknown>, key: string, exists: (id: string) => boolean): string | null | undefined {
  if (!has(body, key)) return undefined
  const v = body[key]
  if (v === null || v === '') return null
  if (typeof v !== 'string' || !exists(v)) throw bad(`${key} references an unknown id`)
  return v
}

const folderExists = (id: string) => db.folders.some((f) => f.id === id)

function formText(form: FormData, keys: string[]): string {
  for (const key of keys) {
    const v = form.get(key)
    if (typeof v === 'string' && v.trim()) return v.trim()
  }
  return ''
}

function formList(form: FormData, keys: string[]): string[] {
  const out: string[] = []
  for (const key of keys) {
    for (const v of form.getAll(key)) {
      if (typeof v !== 'string') continue
      for (const part of v.split(',')) {
        const s = part.trim()
        if (s && !out.includes(s)) out.push(s)
      }
    }
  }
  return out
}

function resolveNamed(rows: { id: string; name: string }[], ref: string, label: string): string | null {
  if (!ref) return null
  if (rows.some((r) => r.id === ref)) return ref
  const named = rows.filter((r) => r.name.toLowerCase() === ref.toLowerCase())
  if (named.length === 1) return named[0]!.id
  if (named.length > 1) throw bad(`${label} "${ref}" matches more than one; pass an id`)
  throw new HttpError(400, 'invalid_reference', `unknown ${label} "${ref}"`)
}

function resolveFolder(ref: string): string | null {
  if (!ref) return null
  if (folderExists(ref)) return ref
  const path = ref.startsWith('/') ? ref : `/${ref}`
  const byPath = db.folders.filter((f) => folderPath(f.id).toLowerCase() === path.toLowerCase())
  if (byPath.length === 1) return byPath[0]!.id
  const byName = db.folders.filter((f) => f.name.toLowerCase() === ref.toLowerCase())
  if (byName.length === 1) return byName[0]!.id
  if (byName.length > 1) throw bad(`folder "${ref}" matches more than one folder; pass an id or a path`)
  throw new HttpError(400, 'invalid_reference', `unknown folder "${ref}"`)
}
const tagExists = (id: string) => db.tags.some((t) => t.id === id)
const correspondentExists = (id: string) => db.correspondents.some((c) => c.id === id)
const documentTypeExists = (id: string) => db.documentTypes.some((t) => t.id === id)

function tagIdsField(body: Record<string, unknown>, key = 'tagIds'): string[] | undefined {
  if (!has(body, key) || body[key] === undefined) return undefined
  const v = body[key]
  if (v === null) return []
  if (!Array.isArray(v) || v.some((x) => typeof x !== 'string')) throw bad(`${key} must be an array of ids`)
  const ids = [...new Set(v as string[])]
  const unknown = ids.find((id) => !tagExists(id))
  if (unknown) throw bad(`Unknown tag id: ${unknown}`)
  return ids
}

function getDoc(id: string, { includeTrashed = false } = {}): DocRecord {
  const d = db.docs.find((x) => x.id === id && (includeTrashed || !x.deletedAt))
  if (!d) throw notFound('Document')
  return d
}

function touch(d: DocRecord): void {
  d.updatedAt = now()
}

// ---------------------------------------------------------------- documents

const SORTS: DocumentSort[] = ['createdAt', '-createdAt', 'title', '-title', 'documentDate', '-documentDate']
const STATUSES: DocumentStatus[] = ['pending', 'processing', 'ready', 'failed']

function encodeCursor(offset: number): string {
  return Buffer.from(`o:${offset}`).toString('base64url')
}

function decodeCursor(cursor: string): number {
  const m = Buffer.from(cursor, 'base64url').toString().match(/^o:(\d+)$/)
  if (!m) throw bad('Invalid cursor')
  return Number(m[1])
}

function listDocuments(url: URL): Response {
  const q = url.searchParams
  let docs = liveDocs()
  const folderId = q.get('folderId')
  if (folderId) docs = docs.filter((d) => d.folderId === folderId)
  if (q.get('unfiled') === 'true' || q.get('unfiled') === '1') docs = docs.filter((d) => d.folderId === null)
  if (q.get('inbox') === 'true' || q.get('inbox') === '1') docs = docs.filter((d) => d.folderId === null && d.tagIds.length === 0)
  const tagId = q.get('tagId') || q.get('tag')
  if (tagId) docs = docs.filter((d) => d.tagIds.includes(tagId))
  const correspondentId = q.get('correspondentId') || q.get('from')
  if (correspondentId) docs = docs.filter((d) => d.correspondentId === correspondentId)
  const documentTypeId = q.get('documentTypeId') || q.get('kind')
  if (documentTypeId) docs = docs.filter((d) => d.documentTypeId === documentTypeId)
  docs = applyOrganizeFilters(docs, q)
  const status = q.get('status')
  if (status) {
    if (!STATUSES.includes(status as DocumentStatus)) throw bad('Invalid status')
    docs = docs.filter((d) => d.status === status)
  }

  const sort = (q.get('sort') || '-createdAt') as DocumentSort
  const byField = fieldSorted(docs, sort)
  if (byField) {
    docs = byField
  } else if (!SORTS.includes(sort)) throw bad('Invalid sort')
  if (!byField) {
  const desc = sort.startsWith('-')
  const field = (desc ? sort.slice(1) : sort) as 'createdAt' | 'title' | 'documentDate'
  docs.sort((a, b) => {
    let c: number
    if (field === 'title') c = a.title.localeCompare(b.title, 'en', { sensitivity: 'base' })
    else if (field === 'documentDate') {
      const av = a.documentDate
      const bv = b.documentDate
      if (av === bv) c = 0
      else if (av === null) return 1
      else if (bv === null) return -1
      else c = av.localeCompare(bv)
    } else c = a.createdAt.localeCompare(b.createdAt)
    return (desc ? -c : c) || (desc ? b.id.localeCompare(a.id) : a.id.localeCompare(b.id))
  })
  }

  const limitRaw = Number(q.get('limit') ?? 50)
  const limit = Number.isFinite(limitRaw) ? Math.min(200, Math.max(1, Math.floor(limitRaw))) : 50
  const cursor = q.get('cursor')
  const offset = cursor ? decodeCursor(cursor) : 0
  const items = docs.slice(offset, offset + limit).map(toDocument)
  const next = offset + limit < docs.length ? encodeCursor(offset + limit) : null
  return json({ items, nextCursor: next, total: docs.length })
}

function titleFromFilename(name: string): string {
  const base = name.replace(/\.[^.]+$/, '').replace(/[-_]+/g, ' ').replace(/\s+/g, ' ').trim() || 'Untitled'
  return base.charAt(0).toUpperCase() + base.slice(1)
}

function kindFromUpload(name: string, mime: string): Kind {
  const n = name.toLowerCase()
  if (/receipt|kvitto|beleg/.test(n)) return 'receipt'
  if (mime.startsWith('image/')) return 'photo'
  if (mime.startsWith('text/')) return 'note'
  if (/statement|kontoauszug/.test(n)) return 'bank'
  if (/payslip|paystub|salary/.test(n)) return 'payslip'
  if (/invoice|bill|rechnung/.test(n)) return 'invoice'
  if (/w-?2|1099|1040|tax/.test(n)) return 'tax'
  if (/contract|agreement/.test(n)) return 'contract'
  if (/policy|insurance/.test(n)) return 'insurance'
  return 'letter'
}

const STAGES: [JobStage, number][] = [
  ['queued', 0],
  ['extracting', 0.15],
  ['ocr', 0.3],
  ['ocr', 0.5],
  ['ocr', 0.7],
  ['thumbnail', 0.85],
  ['indexing', 0.95],
  ['done', 1],
]

function simulateProcessing(doc: DocRecord): void {
  const jobId = `job_${doc.id}_${Date.now().toString(36)}`
  const job = { jobId, documentId: doc.id, filename: doc.originalFilename, stage: 'queued' }
  db.jobs.set(jobId, job)
  const jobs = db.jobs
  const rng = mulberry32(hashStr(jobId))
  const fail = /fail/i.test(doc.originalFilename)
  let i = 0

  const step = () => {
    if (!db.docs.includes(doc)) {
      jobs.delete(jobId)
      return
    }
    const entry = STAGES[i]
    if (!entry) return
    const [stage, progress] = entry
    job.stage = stage
    emitJob({ jobId, documentId: doc.id, filename: doc.originalFilename, stage, progress })

    if (stage === 'extracting') {
      doc.status = 'processing'
      touch(doc)
      emitDocument('updated', doc.id)
    }
    if (stage === 'ocr' && fail) {
      const error = 'OCR failed: the file appears to be corrupted'
      doc.status = 'failed'
      doc.error = error
      touch(doc)
      jobs.delete(jobId)
      emitJob({ jobId, documentId: doc.id, filename: doc.originalFilename, stage: 'failed', progress, error })
      emitDocument('updated', doc.id)
      return
    }
    if (stage === 'done') {
      doc.status = 'ready'
      doc.pageCount = doc.mimeType.startsWith('image/') ? 1 : int(rng, 1, 4)
      doc.hasArchive = doc.mimeType === 'application/pdf' || doc.mimeType.startsWith('image/')
      doc.documentDate ??= TODAY
      doc.content = generateContent({
        id: doc.id,
        kind: doc.kind,
        title: doc.title,
        correspondent: correspondentName(doc.correspondentId),
        date: doc.documentDate,
      })
      touch(doc)
      jobs.delete(jobId)
      emitDocument('updated', doc.id)
      return
    }
    i++
    const [min, max] = mockConfig.stageDelay
    const t = setTimeout(step, int(rng, min, max))
    t.unref?.()
  }
  const t = setTimeout(step, 30)
  t.unref?.()
}

async function uploadDocuments(req: Request): Promise<Response> {
  let form: FormData
  try {
    form = await req.formData()
  } catch {
    throw bad('Expected multipart/form-data')
  }
  const files = form.getAll('file').filter((v): v is File => typeof v !== 'string')
  if (files.length === 0) throw bad('At least one file is required')
  const folderId = resolveFolder(formText(form, ['folderId', 'folder']))
  const correspondentId = resolveNamed(db.correspondents, formText(form, ['correspondentId', 'correspondent']), 'correspondent')
  const documentTypeId = resolveNamed(db.documentTypes, formText(form, ['documentTypeId', 'documentType', 'kind']), 'kind')
  const tagIds = formList(form, ['tagIds', 'tagId', 'tags', 'tag']).map((ref) => {
    const id = resolveNamed(db.tags, ref, 'tag')
    if (!id) throw bad('tag is required')
    return id
  })
  const entityIds = formList(form, ['entityIds', 'entityId', 'entities', 'entity']).map(resolveEntityRef)
  const titleRaw = form.get('title')
  const title = typeof titleRaw === 'string' && titleRaw.trim() ? titleRaw.trim() : null
  const notes = formText(form, ['notes'])
  const location = formText(form, ['location'])
  let documentDate: string | null = null
  const dateRaw = formText(form, ['documentDate'])
  if (dateRaw) {
    if (!/^\d{4}-\d{2}-\d{2}/.test(dateRaw)) throw bad('documentDate must be YYYY-MM-DD')
    documentDate = dateRaw.slice(0, 10)
  }

  const items: UploadedDocument[] = []
  const created: DocRecord[] = []
  for (const file of files) {
    const bytes = new Uint8Array(await file.arrayBuffer())
    const checksum = createHash('sha256').update(bytes).digest('hex')
    const existing = liveDocs().find((d) => d.checksum === checksum)
    if (existing) {
      items.push({ ...toDocument(existing), duplicate: true })
      continue
    }
    const mime = file.type || 'application/octet-stream'
    const ts = now()
    db.seq.doc += 1
    const doc: DocRecord = {
      id: `doc_${String(db.seq.doc).padStart(3, '0')}`,
      title: title && files.length === 1 ? title : titleFromFilename(file.name),
      originalFilename: file.name || 'upload',
      mimeType: mime,
      size: file.size,
      pageCount: null,
      checksum,
      status: 'pending',
      error: null,
      folderId,
      correspondentId,
      documentTypeId,
      tagIds,
      asn: null,
      documentDate,
      createdAt: ts,
      updatedAt: ts,
      hasArchive: false,
      notes,
      location,
      kind: kindFromUpload(file.name, mime),
      content: '',
      deletedAt: null,
      bytes,
    }
    db.docs.push(doc)
    if (entityIds.length) setDocumentEntities(doc.id, entityIds)
    created.push(doc)
    items.push(toDocument(doc))
  }
  for (const doc of created) {
    emitDocument('created', doc.id)
    simulateProcessing(doc)
  }
  return json({ items }, 201)
}

async function patchDocument(req: Request, id: string): Promise<Response> {
  const d = getDoc(id)
  const body = await readJson(req)
  const title = str(body, 'title')
  if (title !== undefined && !title.trim()) throw bad('title must not be empty')
  const folderId = refField(body, 'folderId', folderExists)
  const correspondentId = refField(body, 'correspondentId', correspondentExists)
  const documentTypeId = refField(body, 'documentTypeId', documentTypeExists)
  const tagIds = tagIdsField(body)
  let documentDate: string | null | undefined
  if (has(body, 'documentDate')) {
    const v = body.documentDate
    if (v === null || v === '') documentDate = null
    else if (typeof v === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(v) && !Number.isNaN(Date.parse(v))) documentDate = v
    else throw bad('documentDate must be YYYY-MM-DD')
  }
  let asn: number | null | undefined
  if (has(body, 'asn')) {
    const v = body.asn
    if (v === null || v === '') asn = null
    else if (typeof v === 'number' && Number.isInteger(v) && v >= 0) asn = v
    else throw bad('asn must be a non-negative integer')
  }
  let notes: string | undefined
  if (has(body, 'notes')) {
    const v = body.notes
    if (v !== null && typeof v !== 'string') throw bad('notes must be a string')
    notes = v ?? ''
  }

  if (title !== undefined) d.title = title.trim()
  if (folderId !== undefined) d.folderId = folderId
  if (correspondentId !== undefined) d.correspondentId = correspondentId
  if (documentTypeId !== undefined) d.documentTypeId = documentTypeId
  if (tagIds !== undefined) d.tagIds = tagIds
  if (documentDate !== undefined) d.documentDate = documentDate
  if (asn !== undefined) d.asn = asn
  if (notes !== undefined) d.notes = notes
  if (has(body, 'excludeFromAi')) {
    if (typeof body.excludeFromAi !== 'boolean') throw bad('excludeFromAi must be a boolean')
    d.excludeFromAi = body.excludeFromAi
  }
  const orgError = patchOrganize(d, body)
  if (orgError) throw bad(orgError)
  touch(d)
  emitDocument('updated', d.id)
  return json(toDocument(d))
}

function trashDoc(d: DocRecord): void {
  d.deletedAt = now()
  emitDocument('deleted', d.id)
}

const BULK_ACTIONS: BulkAction[] = [
  'delete',
  'move',
  'addTags',
  'removeTags',
  'setCorrespondent',
  'setDocumentType',
  'addEntities',
  'removeEntities',
  'setEntities',
  'setSensitivity',
  'setSpace',
  'setExcludeFromAi',
]

async function bulk(req: Request): Promise<Response> {
  const body = await readJson(req)
  const ids = body.ids
  if (!Array.isArray(ids) || ids.some((x) => typeof x !== 'string')) throw bad('ids must be an array of ids')
  const action = body.action as BulkAction
  if (!BULK_ACTIONS.includes(action)) throw bad('Unknown bulk action')
  const docs = liveDocs().filter((d) => (ids as string[]).includes(d.id))

  let apply: (d: DocRecord) => void
  switch (action) {
    case 'delete':
      for (const d of docs) trashDoc(d)
      return json({ updated: docs.length })
    case 'move': {
      const folderId = refField(body, 'folderId', folderExists) ?? null
      apply = (d) => (d.folderId = folderId)
      break
    }
    case 'addTags': {
      const tagIds = tagIdsField(body) ?? []
      apply = (d) => (d.tagIds = [...new Set([...d.tagIds, ...tagIds])])
      break
    }
    case 'removeTags': {
      const tagIds = tagIdsField(body) ?? []
      apply = (d) => (d.tagIds = d.tagIds.filter((t) => !tagIds.includes(t)))
      break
    }
    case 'setCorrespondent': {
      const correspondentId = refField(body, 'correspondentId', correspondentExists) ?? null
      apply = (d) => (d.correspondentId = correspondentId)
      break
    }
    case 'setDocumentType': {
      const documentTypeId = refField(body, 'documentTypeId', documentTypeExists) ?? null
      apply = (d) => (d.documentTypeId = documentTypeId)
      break
    }
    case 'addEntities':
    case 'removeEntities':
    case 'setEntities': {
      const entityIds = body.entityIds
      if (!Array.isArray(entityIds) || entityIds.some((x) => typeof x !== 'string')) throw bad('entityIds must be an array of ids')
      bulkEntities(
        docs.map((d) => d.id),
        action,
        entityIds as string[],
      )
      apply = () => {}
      break
    }
    case 'setSensitivity': {
      const level = body.sensitivity
      if (level !== 'normal' && level !== 'sensitive' && level !== 'secret') throw bad('sensitivity must be normal, sensitive or secret')
      apply = (d) => {
        const wasNormal = d.sensitivity !== 'sensitive' && d.sensitivity !== 'secret'
        d.sensitivity = level
        if ((level === 'sensitive' || level === 'secret') && wasNormal) d.excludeFromAi = true
      }
      break
    }
    case 'setExcludeFromAi': {
      if (typeof body.excludeFromAi !== 'boolean') throw bad('excludeFromAi must be a boolean')
      const exclude = body.excludeFromAi
      apply = (d) => (d.excludeFromAi = exclude)
      break
    }
    case 'setSpace': {
      const spaceId = typeof body.spaceId === 'string' ? body.spaceId : null
      apply = (d) => (d.spaceId = spaceId)
      break
    }
    default:
      throw bad('Unknown bulk action')
  }
  for (const d of docs) {
    apply(d)
    touch(d)
    emitDocument('updated', d.id)
  }
  return json({ updated: docs.length })
}

function docBytes(d: DocRecord, forDownloadOriginal: boolean): { bytes: Uint8Array; type: string; filename: string } {
  const servable = d.mimeType === 'application/pdf' || d.mimeType.startsWith('image/')
  if (d.bytes && (servable || forDownloadOriginal)) {
    return { bytes: d.bytes, type: d.mimeType, filename: d.originalFilename }
  }
  if (forDownloadOriginal && d.mimeType.startsWith('text/')) {
    return { bytes: new TextEncoder().encode(d.content), type: d.mimeType, filename: d.originalFilename }
  }
  const cor = correspondentName(d.correspondentId)
  const pdf = generatePdf({
    title: d.title,
    correspondent: cor,
    date: d.documentDate,
    text: d.content || `${d.title}\n\nThis document is still being processed.`,
    pageCount: d.pageCount ?? 1,
    accent: hslToRgb(accentHsl(d.correspondentId)),
    paper: hashStr(d.id) % 4 === 0 ? 'a4' : 'letter',
    seed: d.id,
  })
  const filename = forDownloadOriginal && d.mimeType === 'application/pdf'
    ? d.originalFilename
    : `${d.originalFilename.replace(/\.[^.]+$/, '')}.pdf`
  return { bytes: pdf, type: 'application/pdf', filename }
}

function fileResponse(d: DocRecord, disposition: 'inline' | 'attachment', original: boolean): Response {
  const { bytes, type, filename } = docBytes(d, original)
  return new Response(arrayBuffer(bytes), {
    headers: {
      'Content-Type': type,
      'Content-Length': String(bytes.byteLength),
      'Content-Disposition': contentDisposition(disposition, filename),
      'Cache-Control': 'no-cache',
    },
  })
}

function thumbnail(d: DocRecord): Response {
  if (d.status === 'pending') throw new HttpError(404, 'not_found', 'Thumbnail not generated yet')
  const svg = generateThumbnail({
    id: d.id,
    title: d.title,
    kind: d.kind,
    mimeType: d.mimeType,
    correspondentId: d.correspondentId,
    correspondent: correspondentName(d.correspondentId),
  })
  return new Response(svg, { headers: { 'Content-Type': 'image/svg+xml', 'Cache-Control': 'no-cache' } })
}

// ---------------------------------------------------------------- folders

async function createFolder(req: Request): Promise<Response> {
  const body = await readJson(req)
  const name = requireName(body)
  if (name.includes('/')) throw bad('Folder names cannot contain "/"')
  const parentId = refField(body, 'parentId', folderExists) ?? null
  if (db.folders.some((f) => f.parentId === parentId && f.name.toLowerCase() === name.toLowerCase())) {
    throw conflict(`A folder named "${name}" already exists here`)
  }
  const id = slugId('fld', name, (x) => db.folders.some((f) => f.id === x))
  const folder = { id, name, parentId, createdAt: now() }
  db.folders.push(folder)
  return json(toFolder(folder), 201)
}

async function patchFolder(req: Request, id: string): Promise<Response> {
  const folder = db.folders.find((f) => f.id === id)
  if (!folder) throw notFound('Folder')
  const body = await readJson(req)
  const name = has(body, 'name') ? requireName(body) : folder.name
  if (name.includes('/')) throw bad('Folder names cannot contain "/"')
  const parentId = has(body, 'parentId') ? refField(body, 'parentId', folderExists) ?? null : folder.parentId
  if (parentId && folderSubtree(id).has(parentId)) throw bad('Cannot move a folder into itself or one of its descendants')
  if (db.folders.some((f) => f.id !== id && f.parentId === parentId && f.name.toLowerCase() === name.toLowerCase())) {
    throw conflict(`A folder named "${name}" already exists here`)
  }
  folder.name = name
  folder.parentId = parentId
  return json(toFolder(folder))
}

function deleteFolder(id: string): Response {
  if (!folderExists(id)) throw notFound('Folder')
  const tree = folderSubtree(id)
  for (const d of db.docs) {
    if (d.folderId && tree.has(d.folderId)) {
      d.folderId = null
      touch(d)
      if (!d.deletedAt) emitDocument('updated', d.id)
    }
  }
  db.folders = db.folders.filter((f) => !tree.has(f.id))
  return noContent()
}

// ---------------------------------------------------------------- tags & co

const HEX = /^#[0-9a-f]{6}$/i

async function createTag(req: Request): Promise<Response> {
  const body = await readJson(req)
  const name = requireName(body)
  if (db.tags.some((t) => t.name.toLowerCase() === name.toLowerCase())) throw conflict(`Tag "${name}" already exists`)
  const color = str(body, 'color') ?? PALETTE[hashStr(name) % PALETTE.length] ?? '#64748b'
  if (!HEX.test(color)) throw bad('color must be a hex color like #3b82f6')
  const parentId = refField(body, 'parentId', tagExists) ?? null
  const tag = { id: slugId('tag', name, tagExists), name, color: color.toLowerCase(), parentId }
  db.tags.push(tag)
  return json(toTag(tag), 201)
}

async function patchTag(req: Request, id: string): Promise<Response> {
  const tag = db.tags.find((t) => t.id === id)
  if (!tag) throw notFound('Tag')
  const body = await readJson(req)
  if (has(body, 'name')) {
    const name = requireName(body)
    if (db.tags.some((t) => t.id !== id && t.name.toLowerCase() === name.toLowerCase())) throw conflict(`Tag "${name}" already exists`)
    tag.name = name
  }
  const color = str(body, 'color')
  if (color !== undefined) {
    if (!HEX.test(color)) throw bad('color must be a hex color like #3b82f6')
    tag.color = color.toLowerCase()
  }
  const parentId = refField(body, 'parentId', tagExists)
  if (parentId !== undefined) {
    if (parentId === id) throw bad('A tag cannot be its own parent')
    tag.parentId = parentId
  }
  return json(toTag(tag))
}

function deleteTag(id: string): Response {
  if (!tagExists(id)) throw notFound('Tag')
  db.tags = db.tags.filter((t) => t.id !== id)
  for (const t of db.tags) if (t.parentId === id) t.parentId = null
  for (const d of db.docs) {
    if (d.tagIds.includes(id)) {
      d.tagIds = d.tagIds.filter((t) => t !== id)
      touch(d)
      if (!d.deletedAt) emitDocument('updated', d.id)
    }
  }
  return noContent()
}

interface NamedResource {
  label: string
  prefix: string
  list: () => NamedRecord[]
  set: (items: NamedRecord[]) => void
  view: (r: NamedRecord) => unknown
  field: 'correspondentId' | 'documentTypeId'
}

const correspondents: NamedResource = {
  label: 'Correspondent',
  prefix: 'cor',
  list: () => db.correspondents,
  set: (items) => (db.correspondents = items),
  view: toCorrespondent,
  field: 'correspondentId',
}

const documentTypes: NamedResource = {
  label: 'Document type',
  prefix: 'dt',
  list: () => db.documentTypes,
  set: (items) => (db.documentTypes = items),
  view: toDocumentType,
  field: 'documentTypeId',
}

async function createNamed(res: NamedResource, req: Request): Promise<Response> {
  const name = requireName(await readJson(req))
  if (res.list().some((r) => r.name.toLowerCase() === name.toLowerCase())) throw conflict(`${res.label} "${name}" already exists`)
  const item = { id: slugId(res.prefix, name, (x) => res.list().some((r) => r.id === x)), name }
  res.list().push(item)
  return json(res.view(item), 201)
}

async function patchNamed(res: NamedResource, req: Request, id: string): Promise<Response> {
  const item = res.list().find((r) => r.id === id)
  if (!item) throw notFound(res.label)
  const body = await readJson(req)
  if (has(body, 'name')) {
    const name = requireName(body)
    if (res.list().some((r) => r.id !== id && r.name.toLowerCase() === name.toLowerCase())) throw conflict(`${res.label} "${name}" already exists`)
    item.name = name
  }
  return json(res.view(item))
}

function deleteNamed(res: NamedResource, id: string): Response {
  if (!res.list().some((r) => r.id === id)) throw notFound(res.label)
  res.set(res.list().filter((r) => r.id !== id))
  for (const d of db.docs) {
    if (d[res.field] === id) {
      d[res.field] = null
      touch(d)
      if (!d.deletedAt) emitDocument('updated', d.id)
    }
  }
  return noContent()
}

// ---------------------------------------------------------------- auth

async function setup(req: Request): Promise<Response> {
  if (!db.needsSetup) throw conflict('Crate is already set up')
  const body = await readJson(req)
  const username = str(body, 'username')?.trim()
  const password = str(body, 'password') ?? ''
  if (!username) throw bad('username is required')
  if (password.length < 8) throw bad('password must be at least 8 characters')
  const user: User = {
    id: slugId('usr', username, (x) => db.users.some((u) => u.id === x)),
    username,
    displayName: str(body, 'displayName')?.trim() || username,
    email: str(body, 'email')?.trim() ?? '',
    role: 'admin',
    createdAt: now(),
  }
  db.users.push(user)
  db.session = user
  db.needsSetup = false
  if (body.starterSet === true) applyStarterSet(true)
  return json(user, 201)
}

async function login(req: Request): Promise<Response> {
  const body = await readJson(req)
  const username = str(body, 'username')?.trim().toLowerCase() ?? ''
  const password = str(body, 'password') ?? ''
  const user = db.users.find((u) => u.username.toLowerCase() === username)
  if (!user || password.length < 1) throw new HttpError(401, 'invalid_credentials', 'Invalid username or password')
  db.session = user
  return json(user)
}

// ---------------------------------------------------------------- router

type Handler = (req: Request, url: URL, params: string[]) => Response | Promise<Response>
interface Route {
  method: string
  pattern: RegExp
  handler: Handler
  public?: boolean
}

const routes: Route[] = []
function route(method: string, path: string, handler: Handler, isPublic = false): void {
  const pattern = new RegExp(`^${path.replace(/:\w+/g, '([^/]+)')}$`)
  routes.push({ method, pattern, handler, public: isPublic })
}

route('GET', '/setup/status', () => json({ needsSetup: db.needsSetup, version: VERSION }), true)
route('POST', '/setup', (req) => setup(req), true)
route('POST', '/auth/login', (req) => login(req), true)
route('POST', '/auth/logout', () => {
  db.session = null
  return noContent()
}, true)
route('GET', '/auth/me', () => json(db.session))
route('PATCH', '/auth/me', async (req) => {
  if (!db.session) throw new HttpError(401, 'unauthorized', 'sign in required')
  const body = await readJson(req)
  const next = { ...db.session }
  if (typeof body.displayName === 'string') {
    const name = body.displayName.trim()
    if (!name || name.length > 128) throw bad('display name must be 1-128 characters')
    next.displayName = name
  }
  if (typeof body.email === 'string') {
    const email = body.email.trim()
    if (email && !email.includes('@')) throw bad('email address is invalid')
    if (email && db.users.some((u) => u.id !== next.id && u.email.toLowerCase() === email.toLowerCase())) {
      throw conflict('that email address is already in use')
    }
    next.email = email
  }
  if (typeof body.username === 'string' && body.username.trim().toLowerCase() !== next.username.toLowerCase()) {
    if (typeof body.currentPassword !== 'string' || body.currentPassword.length < 1) {
      throw new HttpError(401, 'invalid_credentials', 'current password is incorrect')
    }
    const username = body.username.trim()
    if (!/^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$/.test(username)) throw bad('username must be 1-64 characters: letters, digits, ., _, @ or -')
    if (db.users.some((u) => u.id !== next.id && u.username.toLowerCase() === username.toLowerCase())) {
      throw conflict('that username is already in use')
    }
    next.username = username
  }
  Object.assign(db.session, next)
  const listed = db.users.find((u) => u.id === next.id)
  if (listed) Object.assign(listed, { displayName: next.displayName, email: next.email, username: next.username })
  return json(db.session)
})
route('POST', '/auth/password', async (req) => {
  const body = await readJson(req)
  if (typeof body.newPassword !== 'string' || body.newPassword.length < 8) throw bad('password must be at least 8 characters')
  return noContent()
})

// API tokens and users live only for the dev session.
const mockTokens: ApiToken[] = []
route('GET', '/auth/tokens', () => json({ items: mockTokens }))
route('POST', '/auth/tokens', async (req) => {
  const body = await readJson(req)
  const name = String(body.name ?? '').trim()
  if (!name) throw bad('name is required')
  const scope = body.scope === 'write' ? 'write' : 'read'
  const token = `crate_${Math.random().toString(36).slice(2)}${Math.random().toString(36).slice(2)}`
  const t: ApiToken = { id: `tok_${++db.seq.id}`, name, prefix: token.slice(0, 12), createdAt: now(), lastUsedAt: null, expiresAt: null, scope }
  mockTokens.push(t)
  return json({ ...t, token }, 201)
})
route('DELETE', '/auth/tokens/:id', (_req, _url, [id]) => {
  const i = mockTokens.findIndex((t) => t.id === id)
  if (i >= 0) mockTokens.splice(i, 1)
  return noContent()
})
route('GET', '/users', () => json({ items: db.users }))
route('POST', '/users', async (req) => {
  const body = await readJson(req)
  const username = String(body.username ?? '').trim()
  if (!username) throw bad('username is required')
  if (db.users.some((u) => u.username === username)) throw conflict('username already exists')
  const user: User = {
    id: `usr_${++db.seq.id}`,
    username,
    displayName: String(body.displayName ?? '') || username,
    email: String(body.email ?? ''),
    role: body.role === 'admin' ? 'admin' : 'member',
    createdAt: now(),
  }
  db.users.push(user)
  return json(user, 201)
})
route('PATCH', '/users/:id', async (req, _url, [id]) => {
  const user = db.users.find((u) => u.id === id) as (User & { disabled?: boolean }) | undefined
  if (!user) throw new HttpError(404, 'not_found', 'user not found')
  const body = await readJson(req)
  const next = { ...user }
  if (typeof body.displayName === 'string') next.displayName = body.displayName.trim() || user.displayName
  if (typeof body.email === 'string') {
    const email = body.email.trim()
    if (email && db.users.some((u) => u.id !== id && u.email.toLowerCase() === email.toLowerCase())) {
      throw conflict('that email address is already in use')
    }
    next.email = email
  }
  if (typeof body.username === 'string') {
    const username = body.username.trim()
    if (!username) throw bad('username is required')
    if (db.users.some((u) => u.id !== id && u.username.toLowerCase() === username.toLowerCase())) {
      throw conflict('that username is already in use')
    }
    next.username = username
  }
  if (body.role === 'admin' || body.role === 'member') next.role = body.role
  if (typeof body.disabled === 'boolean') {
    if (body.disabled && id === db.session?.id) throw bad('you cannot disable your own account')
    next.disabled = body.disabled
  }
  const admins = db.users.filter((u) => u.id !== id && u.role === 'admin' && !(u as { disabled?: boolean }).disabled)
  if ((next.role !== 'admin' || next.disabled) && !admins.length) {
    throw new HttpError(409, 'last_admin', 'at least one enabled admin is required')
  }
  Object.assign(user, next)
  return json(user)
})
route('POST', '/users/:id/password', async (req, _url, [id]) => {
  if (!db.users.some((u) => u.id === id)) throw new HttpError(404, 'not_found', 'user not found')
  const password = String((await readJson(req)).password ?? '')
  if (password.length < 8) throw bad('password must be at least 8 characters')
  return noContent()
})

route('GET', '/documents', (_req, url) => listDocuments(url))
route('POST', '/documents', (req) => uploadDocuments(req))
route('POST', '/documents/bulk', (req) => bulk(req))
route('GET', '/documents/:id', (_req, _url, [id]) => json(toDocument(getDoc(id ?? ''))))
route('PATCH', '/documents/:id', (req, _url, [id]) => patchDocument(req, id ?? ''))
route('DELETE', '/documents/:id', (_req, _url, [id]) => {
  trashDoc(getDoc(id ?? ''))
  return noContent()
})
route('POST', '/documents/:id/reprocess', (_req, _url, [id]) => {
  const d = getDoc(id ?? '')
  d.status = 'pending'
  d.error = null
  touch(d)
  emitDocument('updated', d.id)
  return json(toDocument(d), 202)
})
route('POST', '/documents/:id/restore', (_req, _url, [id]) => {
  const d = db.docs.find((x) => x.id === id && x.deletedAt)
  if (!d) throw notFound('Trashed document')
  d.deletedAt = null
  touch(d)
  emitDocument('updated', d.id)
  return json(toDocument(d))
})
route('GET', '/documents/:id/content', (_req, _url, [id]) => json({ text: getDoc(id ?? '').content }))
route('GET', '/documents/:id/thumbnail', (_req, _url, [id]) => thumbnail(getDoc(id ?? '', { includeTrashed: true })))
route('GET', '/documents/:id/preview', (_req, _url, [id]) => fileResponse(getDoc(id ?? ''), 'inline', false))
route('GET', '/documents/:id/download', (_req, url, [id]) =>
  fileResponse(getDoc(id ?? ''), 'attachment', url.searchParams.get('original') === 'true'))
route('GET', '/trash', () => {
  const items = db.docs
    .filter((d) => d.deletedAt)
    .sort((a, b) => (b.deletedAt ?? '').localeCompare(a.deletedAt ?? ''))
    .map((d) => ({ ...toDocument(d), deletedAt: d.deletedAt }))
  return json({ items })
})
route('DELETE', '/trash', () => {
  db.docs = db.docs.filter((d) => !d.deletedAt)
  return noContent()
})
route('DELETE', '/trash/:id', (_req, _url, [id]) => {
  const i = db.docs.findIndex((d) => d.id === id && d.deletedAt)
  if (i < 0) throw notFound('Trashed document')
  db.docs.splice(i, 1)
  return noContent()
})

route('GET', '/folders', () => json({ items: db.folders.map(toFolder).sort((a, b) => a.path.localeCompare(b.path)) }))
route('POST', '/folders', (req) => createFolder(req))
route('PATCH', '/folders/:id', (req, _url, [id]) => patchFolder(req, id ?? ''))
route('DELETE', '/folders/:id', (_req, _url, [id]) => deleteFolder(id ?? ''))

route('GET', '/tags', () => json({ items: db.tags.map(toTag).sort((a, b) => a.name.localeCompare(b.name)) }))
route('POST', '/tags', (req) => createTag(req))
route('PATCH', '/tags/:id', (req, _url, [id]) => patchTag(req, id ?? ''))
route('DELETE', '/tags/:id', (_req, _url, [id]) => deleteTag(id ?? ''))

for (const [path, res] of [['/correspondents', correspondents], ['/document-types', documentTypes]] as const) {
  route('GET', path, () => json({ items: [...res.list()].sort((a, b) => a.name.localeCompare(b.name)).map(res.view) }))
  route('POST', path, (req) => createNamed(res, req))
  route('PATCH', `${path}/:id`, (req, _url, [id]) => patchNamed(res, req, id ?? ''))
  route('DELETE', `${path}/:id`, (_req, _url, [id]) => deleteNamed(res, id ?? ''))
}

route('GET', '/search', (_req, url) => {
  const q = url.searchParams
  const limitRaw = Number(q.get('limit') ?? 20)
  const limit = Number.isFinite(limitRaw) ? Math.min(200, Math.max(1, Math.floor(limitRaw))) : 20
  const result = search({ q: q.get('q') ?? '', limit, folderId: q.get('folderId'), tagId: q.get('tagId') })
  const mode = q.get('mode')
  if (mode === 'semantic' || mode === 'hybrid' || mode === 'keyword') return json({ ...result, mode })
  return json(result)
})

route('GET', '/stats', () => {
  const live = liveDocs()
  const stats: Stats = {
    documents: live.length,
    inbox: live.filter((d) => d.folderId === null && d.tagIds.length === 0).length,
    needsReview: reviewCount(),
    processing: live.filter((d) => d.status === 'pending' || d.status === 'processing').length,
    storageBytes: live.reduce((s, d) => s + d.size, 0),
    tags: db.tags.length,
    folders: db.folders.length,
  }
  return json(stats)
})

route('GET', '/settings', () => json(db.settings))
route('PATCH', '/settings', async (req) => {
  db.settings = { ...db.settings, ...(await readJson(req)) }
  return json(db.settings)
})

registerAutomationRoutes(route, { bad, notFound, forbidden })
registerSourceRoutes(route, { json, bad, forbidden, noContent })
registerCaptureRoutes(route, { json, bad, notFound, noContent })
registerGraphRoutes(route, { notFound })
registerAIRoutes(route, { json, bad, notFound, forbidden })
registerSmartRoutes(route, { json, bad, notFound, noContent })
registerReliabilityRoutes(route, { json, bad, notFound, noContent })
registerAccessRoutes(route, { json, bad, notFound, noContent })
registerSSORoutes(route, { json, bad, notFound, noContent })

route('GET', '/system/status', () => {
  const live = liveDocs()
  const status: SystemStatus = {
    version: VERSION,
    database: 'sqlite (mock)',
    ocrAvailable: true,
    thumbnailerAvailable: true,
    queue: {
      pending: live.filter((d) => d.status === 'pending').length,
      running: live.filter((d) => d.status === 'processing').length,
      failed: live.filter((d) => d.status === 'failed').length,
    },
    lowResource: false,
  }
  return json(status)
})

export const API_PREFIX = '/api/v1'

export async function handle(req: Request): Promise<Response> {
  const url = new URL(req.url)
  const path = url.pathname.slice(API_PREFIX.length).replace(/\/+$/, '') || '/'
  try {
    const organized = await tryOrganize(req, url, path)
    if (organized) return organized
    let pathMatched = false
    for (const r of routes) {
      const m = r.pattern.exec(path)
      if (!m) continue
      pathMatched = true
      if (r.method !== req.method) continue
      if (!r.public && !db.session) throw new HttpError(401, 'unauthorized', 'Authentication required')
      const params = m.slice(1).map((p) => decodeURIComponent(p))
      return await r.handler(req, url, params)
    }
    if (pathMatched) throw new HttpError(405, 'method_not_allowed', `${req.method} not allowed on ${path}`)
    throw new HttpError(404, 'not_found', `No route for ${req.method} ${path}`)
  } catch (e) {
    if (e instanceof HttpError) return errorResponse(e.status, e.code, e.message)
    if (e instanceof OrganizeError) return errorResponse(e.status, e.code, e.message)
    console.error('[crate-mock]', e)
    return errorResponse(500, 'internal', e instanceof Error ? e.message : String(e))
  }
}
