import type { SearchHit } from '../src/api/types'
import { correspondentName, db, folderSubtree, liveDocs, toDocument, type DocRecord } from './db'

export interface ParsedQuery {
  terms: string[]
  tag: string[]
  from: string[]
  type: string[]
  folder: string[]
  after: string | null
  before: string | null
}

const FILTER_KEYS = new Set(['tag', 'from', 'type', 'kind', 'folder', 'after', 'before'])

export function parseQuery(q: string): ParsedQuery {
  const out: ParsedQuery = { terms: [], tag: [], from: [], type: [], folder: [], after: null, before: null }
  const re = /(\w+):"([^"]*)"?|(\w+):(\S+)|"([^"]*)"?|(\S+)/g
  for (const m of q.matchAll(re)) {
    const key = (m[1] ?? m[3])?.toLowerCase()
    const value = m[2] ?? m[4]
    if (key !== undefined && value !== undefined && FILTER_KEYS.has(key)) {
      if (key === 'after') out.after = value
      else if (key === 'before') out.before = value
      else if (key === 'kind') out.type.push(value)
      else out[key as 'tag' | 'from' | 'type' | 'folder'].push(value)
      continue
    }
    const term = (m[5] ?? m[0]).trim()
    if (term) out.terms.push(term.toLowerCase())
  }
  return out
}

/** Expand a partial date to its period start ('2025' -> '2025-01-01'). */
function periodStart(v: string): string | null {
  const m = v.match(/^(\d{4})(?:-(\d{1,2}))?(?:-(\d{1,2}))?$/)
  if (!m) return null
  return `${m[1]}-${(m[2] ?? '1').padStart(2, '0')}-${(m[3] ?? '1').padStart(2, '0')}`
}

const lc = (s: string) => s.toLowerCase()

function haystack(d: DocRecord): string {
  return lc([d.title, d.content, d.originalFilename, correspondentName(d.correspondentId) ?? ''].join('\n'))
}

function docDate(d: DocRecord): string {
  return d.documentDate ?? d.createdAt.slice(0, 10)
}

export function escapeHtml(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c] ?? c)
}

export function snippet(content: string, terms: string[]): string {
  const text = content.replace(/\s+/g, ' ').trim()
  if (terms.length === 0) {
    return escapeHtml(text.length > 140 ? `${text.slice(0, 140).trimEnd()}…` : text)
  }
  const lower = lc(text)
  let first = -1
  for (const t of terms) {
    const i = lower.indexOf(t)
    if (i >= 0 && (first < 0 || i < first)) first = i
  }
  let start = first < 0 ? 0 : Math.max(0, first - 60)
  if (start > 0) {
    const sp = text.indexOf(' ', start)
    if (sp >= 0 && sp < first) start = sp + 1
  }
  let end = Math.min(text.length, start + 160)
  if (end < text.length) {
    const sp = text.lastIndexOf(' ', end)
    if (sp > Math.max(start, first)) end = sp
  }
  const segment = text.slice(start, end)
  const segLower = lc(segment)

  const ranges: [number, number][] = []
  for (const t of terms) {
    for (let i = segLower.indexOf(t); i >= 0 && t.length > 0; i = segLower.indexOf(t, i + t.length)) {
      ranges.push([i, i + t.length])
    }
  }
  ranges.sort((a, b) => a[0] - b[0])
  const merged: [number, number][] = []
  for (const r of ranges) {
    const last = merged[merged.length - 1]
    if (last && r[0] <= last[1]) last[1] = Math.max(last[1], r[1])
    else merged.push([r[0], r[1]])
  }
  let out = ''
  let pos = 0
  for (const [a, b] of merged) {
    out += escapeHtml(segment.slice(pos, a)) + '<mark>' + escapeHtml(segment.slice(a, b)) + '</mark>'
    pos = b
  }
  out += escapeHtml(segment.slice(pos))
  return `${start > 0 ? '…' : ''}${out}${end < text.length ? '…' : ''}`
}

export interface SearchOptions {
  q: string
  limit: number
  folderId?: string | null
  tagId?: string | null
}

export function search(opts: SearchOptions): { items: SearchHit[]; total: number } {
  const p = parseQuery(opts.q)
  let docs = liveDocs()

  const byName = <T extends { id: string; name: string }>(list: T[], names: string[]) =>
    names.map((n) => new Set(list.filter((x) => lc(x.name) === lc(n)).map((x) => x.id)))

  for (const ids of byName(db.tags, p.tag)) docs = docs.filter((d) => d.tagIds.some((t) => ids.has(t)))
  for (const ids of byName(db.correspondents, p.from)) docs = docs.filter((d) => d.correspondentId !== null && ids.has(d.correspondentId))
  for (const ids of byName(db.documentTypes, p.type)) docs = docs.filter((d) => d.documentTypeId !== null && ids.has(d.documentTypeId))
  for (const ids of byName(db.folders, p.folder)) {
    const all = new Set<string>()
    for (const id of ids) for (const sub of folderSubtree(id)) all.add(sub)
    docs = docs.filter((d) => d.folderId !== null && all.has(d.folderId))
  }
  if (p.after) {
    const from = periodStart(p.after)
    if (from) docs = docs.filter((d) => docDate(d) >= from)
  }
  if (p.before) {
    const to = periodStart(p.before)
    if (to) docs = docs.filter((d) => docDate(d) < to)
  }
  if (opts.folderId) {
    const tree = folderSubtree(opts.folderId)
    docs = docs.filter((d) => d.folderId !== null && tree.has(d.folderId))
  }
  if (opts.tagId) {
    const tagId = opts.tagId
    docs = docs.filter((d) => d.tagIds.includes(tagId))
  }
  if (p.terms.length) {
    docs = docs.filter((d) => {
      const h = haystack(d)
      return p.terms.every((t) => h.includes(t))
    })
  }

  const titleHit = (d: DocRecord) => p.terms.length > 0 && p.terms.some((t) => lc(d.title).includes(t))
  docs.sort((a, b) => Number(titleHit(b)) - Number(titleHit(a)) || docDate(b).localeCompare(docDate(a)) || a.id.localeCompare(b.id))

  return {
    total: docs.length,
    items: docs.slice(0, opts.limit).map((d) => ({ document: toDocument(d), snippet: snippet(d.content || d.title, p.terms) })),
  }
}
