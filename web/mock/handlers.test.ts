// @vitest-environment node
import { beforeEach, describe, expect, it } from 'vitest'
import type { Document, DocumentList, Folder, JobEvent, SearchResult } from '../src/api/types'
import { db, resetDb } from './db'
import { subscribe, type MockEvent } from './events'
import { handle, mockConfig } from './handlers'
import { generatePdf, pdfString } from './pdf'

const BASE = 'http://localhost/api/v1'

function call(method: string, path: string, body?: unknown): Promise<Response> {
  const init: RequestInit = { method, headers: { 'X-Requested-With': 'crate' } }
  if (body !== undefined) {
    init.body = JSON.stringify(body)
    init.headers = { ...init.headers, 'Content-Type': 'application/json' }
  }
  return handle(new Request(`${BASE}${path}`, init))
}

async function get<T>(path: string): Promise<T> {
  const res = await call('GET', path)
  expect(res.status).toBe(200)
  return (await res.json()) as T
}

beforeEach(() => {
  resetDb()
})

describe('seed', () => {
  it('has realistic volumes', async () => {
    const list = await get<DocumentList>('/documents?limit=200')
    expect(list.total).toBeGreaterThanOrEqual(65)
    expect(list.items.filter((d) => d.folderId === null)).toHaveLength(15)
    expect(list.items.filter((d) => d.status === 'processing')).toHaveLength(1)
    expect(list.items.filter((d) => d.status === 'failed')).toHaveLength(1)
    expect(db.docs.filter((d) => d.deletedAt)).toHaveLength(2)
    const asns = list.items.map((d) => d.asn).filter((a): a is number => a !== null)
    expect(asns.length).toBeGreaterThan(20)
    expect(new Set(asns).size).toBe(asns.length)
  })

  it('is deterministic', () => {
    const a = JSON.stringify(resetDb().docs.map((d) => [d.id, d.size, d.createdAt, d.asn]))
    const b = JSON.stringify(resetDb().docs.map((d) => [d.id, d.size, d.createdAt, d.asn]))
    expect(a).toBe(b)
  })
})

describe('auth', () => {
  it('rejects unauthenticated requests and supports login', async () => {
    expect((await call('POST', '/auth/logout')).status).toBe(204)
    const res = await call('GET', '/documents')
    expect(res.status).toBe(401)
    expect(await res.json()).toEqual({ error: { code: 'unauthorized', message: expect.any(String) } })
    expect((await call('POST', '/auth/login', { username: 'nobody', password: 'x' })).status).toBe(401)
    const ok = await call('POST', '/auth/login', { username: 'demo', password: 'x' })
    expect(ok.status).toBe(200)
    expect(((await ok.json()) as { displayName: string }).displayName).toBe('Alex Morgan')
    expect((await call('GET', '/auth/me')).status).toBe(200)
  })

  it('handles first-run setup', async () => {
    resetDb({ needsSetup: true })
    expect(await get('/setup/status')).toEqual({ needsSetup: true, version: '0.1.0-mock' })
    expect((await call('GET', '/auth/me')).status).toBe(401)
    expect((await call('POST', '/setup', { username: 'luke', password: 'short' })).status).toBe(400)
    expect((await call('POST', '/setup', { username: 'luke', password: 'long enough' })).status).toBe(201)
    expect((await call('GET', '/auth/me')).status).toBe(200)
    expect((await call('POST', '/setup', { username: 'x', password: 'long enough' })).status).toBe(409)
  })
})

describe('documents list', () => {
  it('filters by folder, tag, unfiled and status', async () => {
    const banking = await get<DocumentList>('/documents?folderId=fld_banking')
    expect(banking.total).toBeGreaterThan(5)
    expect(banking.items.every((d) => d.folderId === 'fld_banking')).toBe(true)

    const tax = await get<DocumentList>('/documents?tagId=tag_tax')
    expect(tax.items.every((d) => d.tagIds.includes('tag_tax'))).toBe(true)

    const unfiled = await get<DocumentList>('/documents?unfiled=true')
    expect(unfiled.total).toBe(15)

    const inbox = await get<DocumentList>('/documents?inbox=true')
    expect(inbox.items.every((d) => d.folderId === null && d.tagIds.length === 0)).toBe(true)
    expect(inbox.total).toBe((await get<{ inbox: number }>('/stats')).inbox)

    const failed = await get<DocumentList>('/documents?status=failed')
    expect(failed.items[0]?.error).toBeTruthy()
  })

  it('sorts and paginates with a cursor', async () => {
    const byTitle = await get<DocumentList>('/documents?sort=title&limit=200')
    const titles = byTitle.items.map((d) => d.title)
    expect(titles).toEqual([...titles].sort((a, b) => a.localeCompare(b, 'en', { sensitivity: 'base' })))

    const first = await get<DocumentList>('/documents?limit=10')
    expect(first.items).toHaveLength(10)
    expect(first.nextCursor).toBeTruthy()
    const created = first.items.map((d) => d.createdAt)
    expect(created).toEqual([...created].sort().reverse())

    const seen = new Set<string>()
    let cursor: string | null = null
    let pages = 0
    do {
      const page: DocumentList = await get<DocumentList>(`/documents?limit=20${cursor ? `&cursor=${cursor}` : ''}`)
      for (const d of page.items) seen.add(d.id)
      cursor = page.nextCursor
      pages++
    } while (cursor)
    expect(seen.size).toBe(first.total)
    expect(pages).toBe(Math.ceil(first.total / 20))
  })
})

describe('document mutations', () => {
  it('patches fields, validates references and clears with null', async () => {
    const res = await call('PATCH', '/documents/doc_001', { title: 'Renamed', tagIds: ['tag_important'], notes: 'hi', asn: null })
    expect(res.status).toBe(200)
    const doc = (await res.json()) as Document
    expect(doc).toMatchObject({ title: 'Renamed', tagIds: ['tag_important'], notes: 'hi', asn: null })
    expect(doc.updatedAt > doc.createdAt).toBe(true)

    expect((await call('PATCH', '/documents/doc_001', { folderId: 'fld_nope' })).status).toBe(400)
    expect((await call('PATCH', '/documents/doc_001', { tagIds: ['tag_nope'] })).status).toBe(400)
    const cleared = (await (await call('PATCH', '/documents/doc_001', { correspondentId: null })).json()) as Document
    expect(cleared.correspondentId).toBeNull()
  })

  it('deletes to trash and restores', async () => {
    const events: MockEvent[] = []
    const off = subscribe((e) => events.push(e))
    expect((await call('DELETE', '/documents/doc_002')).status).toBe(204)
    off()
    expect(events).toContainEqual({ event: 'document', data: { type: 'deleted', id: 'doc_002' } })
    const gone = await call('GET', '/documents/doc_002')
    expect(gone.status).toBe(404)
    expect(((await gone.json()) as { error: { code: string } }).error.code).toBe('not_found')
    const trash = await get<{ items: Document[] }>('/trash')
    expect(trash.items[0]?.id).toBe('doc_002')
    expect(trash.items).toHaveLength(3)
    expect((await call('POST', '/documents/doc_002/restore')).status).toBe(200)
    expect((await call('GET', '/documents/doc_002')).status).toBe(200)
  })

  it('runs bulk actions', async () => {
    const res = await call('POST', '/documents/bulk', { ids: ['doc_001', 'doc_002'], action: 'addTags', tagIds: ['tag_kids'] })
    expect(await res.json()).toEqual({ updated: 2 })
    const kids = await get<DocumentList>('/documents?tagId=tag_kids&limit=200')
    expect(kids.items.map((d) => d.id)).toEqual(expect.arrayContaining(['doc_001', 'doc_002']))
    await call('POST', '/documents/bulk', { ids: ['doc_001'], action: 'move', folderId: null })
    expect((await get<Document>('/documents/doc_001')).folderId).toBeNull()
  })

  it('honors Exclude from AI on a document and in bulk', async () => {
    const listed = await get<DocumentList>('/documents?limit=200')
    const sensitive = listed.items.find((d) => d.sensitivity === 'sensitive')
    expect(sensitive?.excludeFromAi).toBe(true)
    const included = await call('PATCH', `/documents/${sensitive!.id}`, { excludeFromAi: false })
    expect(((await included.json()) as Document).excludeFromAi).toBe(false)
    expect((await get<Document>(`/documents/${sensitive!.id}`)).excludeFromAi).toBe(false)
    await call('POST', '/documents/bulk', { ids: [sensitive!.id, 'doc_001'], action: 'setExcludeFromAi', excludeFromAi: true })
    expect((await get<Document>(`/documents/${sensitive!.id}`)).excludeFromAi).toBe(true)
    expect((await get<Document>('/documents/doc_001')).excludeFromAi).toBe(true)
    await call('POST', '/documents/bulk', { ids: [sensitive!.id, 'doc_001'], action: 'setExcludeFromAi', excludeFromAi: false })
    expect((await get<Document>(`/documents/${sensitive!.id}`)).excludeFromAi).toBe(false)
    expect((await get<Document>('/documents/doc_001')).excludeFromAi).toBe(false)
  })

  it('uploads, detects duplicates and simulates processing', async () => {
    mockConfig.stageDelay = [1, 2]
    const jobs: JobEvent[] = []
    const off = subscribe((e) => {
      if (e.event === 'job') jobs.push(e.data)
    })
    const form = new FormData()
    form.append('file', new File(['hello world'], 'my_tax-letter.txt', { type: 'text/plain' }))
    form.append('file', new File(['broken'], 'FAIL-scan.pdf', { type: 'application/pdf' }))
    const res = await handle(new Request(`${BASE}/documents`, { method: 'POST', body: form }))
    expect(res.status).toBe(201)
    const { items } = (await res.json()) as { items: (Document & { duplicate?: boolean })[] }
    expect(items[0]).toMatchObject({ title: 'My tax letter', status: 'pending', size: 11, mimeType: 'text/plain' })
    expect(items[0]?.checksum).toBe('b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9')

    const dupForm = new FormData()
    dupForm.append('file', new File(['hello world'], 'again.txt', { type: 'text/plain' }))
    const dup = (await (await handle(new Request(`${BASE}/documents`, { method: 'POST', body: dupForm }))).json()) as {
      items: (Document & { duplicate?: boolean })[]
    }
    expect(dup.items[0]).toMatchObject({ id: items[0]?.id, duplicate: true })

    await new Promise((r) => setTimeout(r, 200))
    off()
    mockConfig.stageDelay = [600, 900]
    const okDoc = await get<Document>(`/documents/${items[0]?.id}`)
    expect(okDoc.status).toBe('ready')
    expect(okDoc.pageCount).toBeGreaterThanOrEqual(1)
    const failDoc = await get<Document>(`/documents/${items[1]?.id}`)
    expect(failDoc).toMatchObject({ status: 'failed', error: 'OCR failed: the file appears to be corrupted' })
    const stages = jobs.filter((j) => j.documentId === items[0]?.id).map((j) => j.progress)
    expect(stages).toEqual([0, 0.15, 0.3, 0.5, 0.7, 0.85, 0.95, 1])
    expect(jobs.some((j) => j.documentId === items[1]?.id && j.stage === 'failed')).toBe(true)
  })
})

describe('search', () => {
  it('applies filter syntax', async () => {
    const res = await get<SearchResult>('/search?q=' + encodeURIComponent('tag:tax from:"contoso ltd"'))
    expect(res.total).toBeGreaterThan(0)
    expect(res.items.every((h) => h.document.tagIds.includes('tag_tax') && h.document.correspondentId === 'cor_contoso')).toBe(true)

    const folder = await get<SearchResult>('/search?limit=100&q=folder:taxes')
    const ids = new Set(folder.items.map((h) => h.document.folderId))
    expect([...ids].every((id) => id === 'fld_taxes' || id === 'fld_taxes_2025' || id === 'fld_taxes_2026')).toBe(true)
    expect(ids.has('fld_taxes_2025')).toBe(true)

    const dated = await get<SearchResult>('/search?limit=100&q=type:payslip after:2026-06 before:2026-09')
    expect(dated.items.map((h) => h.document.documentDate)).toEqual(['2026-08-31', '2026-07-31', '2026-06-30'])

    expect((await get<SearchResult>('/search?q=tag:doesnotexist')).total).toBe(0)
  })

  it('matches free text and returns escaped, marked snippets', async () => {
    const res = await get<SearchResult>('/search?q=' + encodeURIComponent('"water & power" bill'))
    expect(res.total).toBeGreaterThan(0)
    const first = res.items[0]
    expect(first?.document.title.toLowerCase()).toContain('bill')
    expect(first?.snippet).toMatch(/<mark>water &amp; power<\/mark>/i)
    expect(first?.snippet).not.toMatch(/&(?!amp;|lt;|gt;|quot;|#39;)/)

    await call('PATCH', '/documents/doc_001', { title: 'Note <b>bold</b>' })
    const xss = db.docs.find((d) => d.id === 'doc_001')
    if (xss) xss.content = 'Watch out for <script>alert("x")</script> in the zebra field'
    const hit = (await get<SearchResult>('/search?q=zebra')).items[0]
    expect(hit?.snippet).toBe('Watch out for &lt;script&gt;alert(&quot;x&quot;)&lt;/script&gt; in the <mark>zebra</mark> field')
  })
})

describe('folders', () => {
  it('creates, rejects duplicates and cycles, recomputes paths', async () => {
    const res = await call('POST', '/folders', { name: 'Archive', parentId: 'fld_finance' })
    expect(res.status).toBe(201)
    expect(((await res.json()) as Folder).path).toBe('/Finance/Archive')
    expect((await call('POST', '/folders', { name: 'archive', parentId: 'fld_finance' })).status).toBe(409)
    expect((await call('POST', '/folders', { name: '  ' })).status).toBe(400)
    expect((await call('PATCH', '/folders/fld_finance', { parentId: 'fld_taxes_2025' })).status).toBe(400)

    await call('PATCH', '/folders/fld_taxes', { parentId: 'fld_home', name: 'Tax returns' })
    const { items } = await get<{ items: Folder[] }>('/folders')
    expect(items.find((f) => f.id === 'fld_taxes_2025')?.path).toBe('/Home/Tax returns/2025')
  })

  it('delete unfiles docs in the whole subtree', async () => {
    const before = await get<DocumentList>('/documents?unfiled=true&limit=200')
    const inTaxes = db.docs.filter((d) => !d.deletedAt && d.folderId?.startsWith('fld_taxes')).length
    expect(inTaxes).toBeGreaterThan(0)
    expect((await call('DELETE', '/folders/fld_taxes')).status).toBe(204)
    const { items } = await get<{ items: Folder[] }>('/folders')
    expect(items.some((f) => f.id.startsWith('fld_taxes'))).toBe(false)
    const after = await get<DocumentList>('/documents?unfiled=true&limit=200')
    expect(after.total).toBe(before.total + inTaxes)
  })
})

describe('files', () => {
  it('serves thumbnails and content', async () => {
    const thumb = await call('GET', '/documents/doc_001/thumbnail')
    expect(thumb.headers.get('content-type')).toBe('image/svg+xml')
    expect(await thumb.text()).toMatch(/^<svg /)
    const { text } = await get<{ text: string }>('/documents/doc_001/content')
    expect(text).toContain('NORTHWIND BANK')
  })

  it('generates a structurally valid PDF', async () => {
    const res = await call('GET', '/documents/doc_001/preview')
    expect(res.headers.get('content-type')).toBe('application/pdf')
    expect(res.headers.get('content-disposition')).toMatch(/^inline;/)
    const pdf = new TextDecoder('latin1').decode(await res.arrayBuffer())
    assertValidPdf(pdf)

    const download = await call('GET', '/documents/doc_001/download?original=true')
    expect(download.headers.get('content-disposition')).toContain('attachment; filename="statement_2025-11.pdf"')

    const multi = new TextDecoder('latin1').decode(
      generatePdf({ title: 'A (tricky) \\ title', correspondent: 'Café', date: '2026-01-01', text: 'x', pageCount: 3 }),
    )
    assertValidPdf(multi)
    expect(multi).toContain('/Count 3')
    expect(multi).toContain('(A \\(tricky\\) \\\\ title)')
    expect(pdfString('a(b)c\\')).toBe('(a\\(b\\)c\\\\)')
  })

  it('opens in pdf.js with the expected pages and text', async () => {
    const pdfjs = await import('pdfjs-dist/legacy/build/pdf.mjs')
    const doc = db.docs.find((d) => d.id === 'doc_001')
    if (doc) doc.pageCount = 2
    const bytes = new Uint8Array(await (await call('GET', '/documents/doc_001/preview')).arrayBuffer())
    const task = pdfjs.getDocument({ data: bytes, verbosity: 0 })
    const pdf = await task.promise
    expect(pdf.numPages).toBe(2)
    const page = await pdf.getPage(1)
    const text = (await page.getTextContent()).items.map((i) => ('str' in i ? i.str : '')).join(' ')
    expect(text).toContain('Northwind checking statement November 2025')
    expect(text).toContain('Closing balance')
    await task.destroy()
  })
})

function assertValidPdf(pdf: string): void {
  expect(pdf.startsWith('%PDF-1.')).toBe(true)
  expect(pdf.trimEnd().endsWith('%%EOF')).toBe(true)
  const startxref = Number(pdf.match(/startxref\n(\d+)\n%%EOF/)?.[1])
  expect(pdf.slice(startxref, startxref + 4)).toBe('xref')
  const header = pdf.slice(startxref).match(/^xref\n0 (\d+)\n/)
  const count = Number(header?.[1])
  const entriesStart = startxref + (header?.[0].length ?? 0)
  for (let i = 1; i < count; i++) {
    const entry = pdf.slice(entriesStart + i * 20, entriesStart + (i + 1) * 20)
    expect(entry).toMatch(/^\d{10} 00000 n \n$/)
    const offset = Number(entry.slice(0, 10))
    expect(pdf.slice(offset).startsWith(`${i} 0 obj`)).toBe(true)
  }
  for (const m of pdf.matchAll(/<< \/Length (\d+) >>\nstream\n/g)) {
    const start = (m.index ?? 0) + m[0].length
    expect(pdf.slice(start + Number(m[1]), start + Number(m[1]) + 10)).toBe('\nendstream')
  }
}
