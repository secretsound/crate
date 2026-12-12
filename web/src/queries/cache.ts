import type { InfiniteData, QueryClient, QueryKey } from '@tanstack/vue-query'
import type { Document, DocumentList, DocumentListParams, ID } from '@/api'
import { hasAllEntities } from '@/lib/entities'
import { qk } from './keys'

type ListData = InfiniteData<DocumentList, string | null>

/** Whether a document still belongs in a list with these filters. */
export function matchesListParams(doc: Document, p: DocumentListParams): boolean {
  if (p.folderId !== undefined && doc.folderId !== p.folderId) return false
  if (p.unfiled && doc.folderId !== null) return false
  if (p.inbox && (doc.folderId !== null || doc.tagIds.length > 0)) return false
  if (p.tagId && !doc.tagIds.includes(p.tagId)) return false
  if (p.correspondentId && doc.correspondentId !== p.correspondentId) return false
  if (p.documentTypeId && doc.documentTypeId !== p.documentTypeId) return false
  if (p.status && doc.status !== p.status) return false
  if (p.needsReview && !doc.needsReview) return false
  if (p.entity?.length && !hasAllEntities(doc, p.entity)) return false
  if (p.dateFrom || p.dateTo) {
    const day = (doc.documentDate ?? doc.createdAt).slice(0, 10)
    if ((p.dateFrom && day < p.dateFrom) || (p.dateTo && day > p.dateTo)) return false
  }
  if (p.toCorrespondentId && doc.toCorrespondentId !== p.toCorrespondentId) return false
  if (p.duplicates && !doc.possibleDuplicateOf) return false
  if (p.hideSuperseded && doc.supersededBy) return false
  if (p.missingFields && !(doc.missingFields?.length)) return false
  return true
}

export type Snapshot = [QueryKey, unknown][]

export function snapshotDocuments(qc: QueryClient): Snapshot {
  return qc.getQueriesData({ queryKey: qk.documents })
}

export function restoreSnapshot(qc: QueryClient, snapshot: Snapshot) {
  for (const [key, data] of snapshot) qc.setQueryData(key, data)
}

function mapLists(qc: QueryClient, fn: (doc: Document, params: DocumentListParams) => Document | null) {
  for (const [key, data] of qc.getQueriesData<ListData>({ queryKey: qk.documentLists() })) {
    if (!data?.pages) continue
    const params = (key[2] ?? {}) as DocumentListParams
    let removed = 0
    const pages = data.pages.map((page) => {
      const items: Document[] = []
      for (const doc of page.items) {
        const next = fn(doc, params)
        if (next) items.push(next)
        else removed++
      }
      return { ...page, items }
    })
    if (removed && pages[0]) pages[0] = { ...pages[0], total: Math.max(0, pages[0].total - removed) }
    qc.setQueryData<ListData>(key, { ...data, pages })
  }
}

/** Applies a local patch to documents everywhere in the cache, dropping them from lists they no longer match. */
export function patchDocuments(qc: QueryClient, ids: ID[], patch: (doc: Document) => Document) {
  const set = new Set(ids)
  mapLists(qc, (doc, params) => {
    if (!set.has(doc.id)) return doc
    const next = patch(doc)
    return matchesListParams(next, params) ? next : null
  })
  for (const id of ids) {
    const cur = qc.getQueryData<Document>(qk.document(id))
    if (cur) qc.setQueryData(qk.document(id), patch(cur))
  }
}

export function removeDocuments(qc: QueryClient, ids: ID[]) {
  const set = new Set(ids)
  mapLists(qc, (doc) => (set.has(doc.id) ? null : doc))
}

export function findCachedDocument(qc: QueryClient, id: ID): Document | undefined {
  const direct = qc.getQueryData<Document>(qk.document(id))
  if (direct) return direct
  for (const [, data] of qc.getQueriesData<ListData>({ queryKey: qk.documentLists() })) {
    for (const page of data?.pages ?? []) {
      const hit = page.items.find((d) => d.id === id)
      if (hit) return hit
    }
  }
  return undefined
}

/** Invalidate everything that can change when documents change. */
export function invalidateDocumentData(qc: QueryClient) {
  return Promise.all([
    qc.invalidateQueries({ queryKey: qk.documents }),
    qc.invalidateQueries({ queryKey: qk.stats }),
    qc.invalidateQueries({ queryKey: qk.folders }),
    qc.invalidateQueries({ queryKey: qk.tags }),
    qc.invalidateQueries({ queryKey: qk.correspondents }),
    qc.invalidateQueries({ queryKey: qk.documentTypes }),
    qc.invalidateQueries({ queryKey: qk.trash }),
    qc.invalidateQueries({ queryKey: qk.searchAll }),
  ])
}
