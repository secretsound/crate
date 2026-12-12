import type { ID } from './types'
import { http } from './client'

/** The graph route keeps at most 200 nodes. */
export const GRAPH_LIMIT = 200

export interface GraphNode {
  id: ID
  title: string
  folderId: ID | null
}

export interface GraphEdge {
  source: ID
  target: ID
  score: number
}

/** GET /api/v1/graph — precomputed neighbors for the similarity view. */
export interface GraphResponse {
  nodes: GraphNode[]
  edges: GraphEdge[]
  truncated?: boolean
}

export interface GraphParams {
  documentId?: ID
  folderId?: ID
  q?: string
  limit?: number
}

export interface SimilarItem {
  id: ID
  title: string
  folderId: ID | null
  score: number
  reason: string
}

/** GET /api/v1/documents/{id}/similar — neighbors, capped at 50 by the server. */
export interface SimilarResponse {
  items: SimilarItem[]
}

const enc = encodeURIComponent

export function getGraph(params: GraphParams = {}, signal?: AbortSignal) {
  return http.get<GraphResponse>('/graph', {
    query: {
      documentId: params.documentId,
      folderId: params.folderId,
      q: params.q,
      limit: params.limit ?? GRAPH_LIMIT,
    },
    signal,
  })
}

export function getSimilar(id: ID, signal?: AbortSignal) {
  return http.get<SimilarResponse>(`/documents/${enc(id)}/similar`, { query: { limit: 50 }, signal })
}
