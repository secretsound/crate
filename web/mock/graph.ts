import { liveDocs, type DocRecord } from './db'

function json(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store' },
  })
}

function tokens(title: string): Set<string> {
  return new Set(
    title
      .toLowerCase()
      .split(/[^a-z0-9]+/)
      .filter((part) => part.length > 2),
  )
}

/** Shared metadata stands in for embeddings until the real neighbor job exists. */
export function pairScore(a: DocRecord, b: DocRecord): { score: number; reason: string } {
  const parts: { score: number; reason: string }[] = []
  if (a.correspondentId && a.correspondentId === b.correspondentId) parts.push({ score: 0.34, reason: 'Same From' })
  if (a.folderId && a.folderId === b.folderId) parts.push({ score: 0.22, reason: 'Same folder' })
  if (a.documentTypeId && a.documentTypeId === b.documentTypeId) parts.push({ score: 0.16, reason: 'Same Kind' })
  const shared = a.tagIds.filter((tag) => b.tagIds.includes(tag)).length
  if (shared) parts.push({ score: Math.min(0.3, shared * 0.12), reason: 'Shared tags' })
  const left = tokens(a.title)
  let overlap = 0
  for (const token of tokens(b.title)) if (left.has(token)) overlap++
  if (overlap) parts.push({ score: Math.min(0.2, overlap * 0.08), reason: 'Similar title' })
  const score = Math.min(0.98, Math.round(parts.reduce((sum, part) => sum + part.score, 0) * 100) / 100)
  parts.sort((x, y) => y.score - x.score)
  return { score, reason: parts[0]?.reason ?? 'Related text' }
}

function limitOf(url: URL): number {
  const raw = Number(url.searchParams.get('limit') ?? 400)
  if (!Number.isFinite(raw)) return 400
  return Math.min(400, Math.max(1, Math.floor(raw)))
}

function asNode(doc: DocRecord) {
  return { id: doc.id, title: doc.title, folderId: doc.folderId }
}

function edgesAmong(docs: DocRecord[], min: number) {
  const edges: { source: string; target: string; score: number }[] = []
  for (let i = 0; i < docs.length; i++) {
    const left = docs[i]
    if (!left) continue
    for (let j = i + 1; j < docs.length; j++) {
      const right = docs[j]
      if (!right) continue
      const { score } = pairScore(left, right)
      if (score < min) continue
      const [source, target] = left.id < right.id ? [left.id, right.id] : [right.id, left.id]
      edges.push({ source, target, score })
    }
  }
  return edges
}

function similar(doc: DocRecord) {
  const items = liveDocs()
    .filter((other) => other.id !== doc.id)
    .map((other) => ({ other, ...pairScore(doc, other) }))
    .filter((item) => item.score > 0)
    .sort((a, b) => b.score - a.score || a.other.title.localeCompare(b.other.title))
    .slice(0, 24)
    .map((item) => ({ id: item.other.id, title: item.other.title, folderId: item.other.folderId, score: item.score, reason: item.reason }))
  return { items }
}

function buildGraph(url: URL) {
  const limit = limitOf(url)
  const documentId = url.searchParams.get('documentId')
  const folderId = url.searchParams.get('folderId')
  const q = (url.searchParams.get('q') ?? '').trim().toLowerCase()
  if (documentId) {
    const focus = liveDocs().find((doc) => doc.id === documentId)
    if (!focus) return { nodes: [], edges: [], truncated: false }
    const ranked = liveDocs()
      .filter((doc) => doc.id !== focus.id)
      .map((doc) => ({ doc, ...pairScore(focus, doc) }))
      .filter((item) => item.score >= 0.2)
      .sort((a, b) => b.score - a.score || a.doc.title.localeCompare(b.doc.title))
    const truncated = ranked.length + 1 > limit
    const picked = [focus, ...ranked.slice(0, Math.max(0, limit - 1)).map((item) => item.doc)]
    return { nodes: picked.map(asNode), edges: edgesAmong(picked, 0.2), truncated }
  }
  let docs = liveDocs()
  if (folderId) docs = docs.filter((doc) => doc.folderId === folderId)
  if (q) docs = docs.filter((doc) => doc.title.toLowerCase().includes(q))
  const truncated = docs.length > limit
  const picked = docs.slice(0, limit)
  return { nodes: picked.map(asNode), edges: edgesAmong(picked, 0.2), truncated }
}

type Route = (method: string, path: string, handler: (req: Request, url: URL, params: string[]) => Response | Promise<Response>) => void

/** Mock stand-in for the similarity graph the AI worker will serve. */
export function registerGraphRoutes(route: Route, deps: { notFound: (what?: string) => Error }) {
  route('GET', '/graph', (_req, url) => json(buildGraph(url)))
  route('GET', '/documents/:id/similar', (_req, _url, params) => {
    const doc = liveDocs().find((item) => item.id === (params[0] ?? ''))
    if (!doc) throw deps.notFound('Document')
    return json(similar(doc))
  })
}
