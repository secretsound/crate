import { apiUrl, http } from './client'
import type {
  ApiToken,
  BulkRequest,
  CreatedApiToken,
  CreateUserRequest,
  Correspondent,
  Document,
  DocumentList,
  DocumentListParams,
  DocumentPatch,
  DocumentType,
  FieldDefinition,
  Folder,
  ID,
  Items,
  LoginRequest,
  SearchParams,
  SearchResult,
  Settings,
  SetupRequest,
  SetupStatus,
  Stats,
  SystemStatus,
  Tag,
  User,
} from './types'

export * from './types'
export * from './automations'
export { ai } from './ai'
export { ApiError, apiUrl, onUnauthorized } from './client'
export { uploadDocuments } from './upload'
export { connectEvents } from './events'

const enc = encodeURIComponent

export const setup = {
  status: () => http.get<SetupStatus>('/setup/status'),
  create: (body: SetupRequest) => http.post<User>('/setup', body),
}

export const auth = {
  login: (body: LoginRequest) => http.post<User>('/auth/login', body, { silent401: true }),
  logout: () => http.post<void>('/auth/logout'),
  me: () => http.get<User>('/auth/me', { silent401: true }),
  changePassword: (body: { currentPassword: string; newPassword: string }) =>
    http.post<void>('/auth/password', body, { silent401: true }),
}

export const tokens = {
  list: () => http.get<Items<ApiToken>>('/auth/tokens'),
  create: (body: { name: string; expiresInDays?: number; scope?: 'read' | 'write' }) => http.post<CreatedApiToken>('/auth/tokens', body),
  remove: (id: ID) => http.delete(`/auth/tokens/${enc(id)}`),
}

export const users = {
  list: () => http.get<Items<User>>('/users'),
  create: (body: CreateUserRequest) => http.post<User>('/users', body),
}

export const documents = {
  list: (params: DocumentListParams = {}, signal?: AbortSignal) =>
    http.get<DocumentList>('/documents', { query: { ...params }, signal }),
  get: (id: ID) => http.get<Document>(`/documents/${enc(id)}`),
  update: (id: ID, patch: DocumentPatch) => http.patch<Document>(`/documents/${enc(id)}`, patch),
  remove: (id: ID) => http.delete(`/documents/${enc(id)}`),
  restore: (id: ID) => http.post<Document>(`/documents/${enc(id)}/restore`),
  bulk: (body: BulkRequest) => http.post<{ updated: number }>('/documents/bulk', body),
  content: (id: ID) => http.get<{ text: string }>(`/documents/${enc(id)}/content`),
  trash: () => http.get<Items<Document>>('/trash'),
  purge: (id: ID) => http.delete(`/trash/${enc(id)}`),
  emptyTrash: () => http.delete('/trash'),
  thumbnailUrl: (id: ID, version?: string) => apiUrl(`/documents/${enc(id)}/thumbnail`, { v: version }),
  previewUrl: (id: ID) => apiUrl(`/documents/${enc(id)}/preview`),
  downloadUrl: (id: ID, original = false) => apiUrl(`/documents/${enc(id)}/download`, { original }),
}

export const folders = {
  list: () => http.get<Items<Folder>>('/folders'),
  create: (body: { name: string; parentId?: ID | null }) => http.post<Folder>('/folders', body),
  update: (id: ID, body: { name?: string; parentId?: ID | null }) => http.patch<Folder>(`/folders/${enc(id)}`, body),
  remove: (id: ID) => http.delete(`/folders/${enc(id)}`),
}

export const tags = {
  list: () => http.get<Items<Tag>>('/tags'),
  create: (body: { name: string; color?: string; parentId?: ID | null }) => http.post<Tag>('/tags', body),
  update: (id: ID, body: { name?: string; color?: string; parentId?: ID | null }) =>
    http.patch<Tag>(`/tags/${enc(id)}`, body),
  remove: (id: ID) => http.delete(`/tags/${enc(id)}`),
}

function namedResource<T>(base: string) {
  return {
    list: () => http.get<Items<T>>(base),
    create: (body: { name: string }) => http.post<T>(base, body),
    update: (id: ID, body: { name: string }) => http.patch<T>(`${base}/${enc(id)}`, body),
    remove: (id: ID) => http.delete(`${base}/${enc(id)}`),
  }
}

export const correspondents = namedResource<Correspondent>('/correspondents')
export const documentTypes = namedResource<DocumentType>('/document-types')

export const search = {
  query: (params: SearchParams, signal?: AbortSignal) =>
    http.get<SearchResult>('/search', { query: { ...params }, signal }),
}

export const stats = {
  get: () => http.get<Stats>('/stats'),
}

export const system = {
  status: () => http.get<SystemStatus>('/system/status'),
  settings: () => http.get<Settings>('/settings'),
  updateSettings: (patch: Settings) => http.patch<Settings>('/settings', patch),
}

export const fields = {
  list: () => http.get<Items<FieldDefinition>>('/fields'),
}
