import type { DocumentListParams, ID, SearchParams } from '@/api'

export const qk = {
  setupStatus: ['setup-status'] as const,
  me: ['me'] as const,
  documents: ['documents'] as const,
  documentLists: () => ['documents', 'list'] as const,
  documentList: (params: DocumentListParams) => ['documents', 'list', params] as const,
  document: (id: ID) => ['documents', 'detail', id] as const,
  content: (id: ID) => ['documents', 'content', id] as const,
  trash: ['trash'] as const,
  folders: ['folders'] as const,
  tags: ['tags'] as const,
  correspondents: ['correspondents'] as const,
  documentTypes: ['document-types'] as const,
  stats: ['stats'] as const,
  search: (params: SearchParams) => ['search', params] as const,
  searchAll: ['search'] as const,
  systemStatus: ['system-status'] as const,
  tokens: ['api-tokens'] as const,
  users: ['users'] as const,
}
