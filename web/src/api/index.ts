import { apiUrl, http } from './client'
import { activeSpaceFilter } from './access'
import type {
  AdminUser,
  ApiToken,
  BulkRequest,
  CreatedApiToken,
  CreateUserRequest,
  Correspondent,
  ConfigDocument,
  DocPage,
  DocVersion,
  Document,
  DocumentList,
  DocumentListParams,
  DocumentPatch,
  DocumentType,
  DuplicatePair,
  FieldDefinition,
  Folder,
  ID,
  Items,
  JobInfo,
  KindField,
  Entity,
  EntityType,
  Relation,
  SavedView,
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
  UserPatch,
} from './types'

export * from './types'
export * from './automations'
export { sources } from './sources'
export { ai } from './ai'
export * from './capture'
export * from './reliability'
export * from './access'
export * from './sso'
export type {
  CloudProvider,
  CloudSource,
  CloudWrite,
  EmailAccount,
  EmailPreset,
  EmailWrite,
  FileRequest,
  FileRequestWrite,
  FolderPostAction,
  FolderSource,
  FolderWrite,
  PublicRequest,
  SourceRun,
  SourceSettingsPatch,
  SourcesStatus,
} from './sources'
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
  /** Resolves with a provider logout URL when SSO sign-out should continue there. */
  logout: () => http.post<{ endSessionUrl?: string } | undefined>('/auth/logout'),
  me: () => http.get<User>('/auth/me', { silent401: true }),
  updateProfile: (body: { displayName?: string; email?: string; username?: string; currentPassword?: string }) =>
    http.patch<User>('/auth/me', body),
  changePassword: (body: { currentPassword: string; newPassword: string }) =>
    http.post<void>('/auth/password', body, { silent401: true }),
}

export const tokens = {
  list: () => http.get<Items<ApiToken>>('/auth/tokens'),
  create: (body: { name: string; expiresInDays?: number; scope?: 'read' | 'write' }) => http.post<CreatedApiToken>('/auth/tokens', body),
  remove: (id: ID) => http.delete(`/auth/tokens/${enc(id)}`),
}

export const users = {
  list: () => http.get<Items<AdminUser>>('/users'),
  create: (body: CreateUserRequest) => http.post<AdminUser>('/users', body),
  update: (id: ID, patch: UserPatch) => http.patch<AdminUser>(`/users/${enc(id)}`, patch),
  resetPassword: (id: ID, password: string) => http.post<void>(`/users/${enc(id)}/password`, { password }),
}

export const documents = {
  list: (params: DocumentListParams = {}, signal?: AbortSignal) =>
    http.get<DocumentList>('/documents', { query: { spaceId: activeSpaceFilter(), ...params }, signal }),
  get: (id: ID) => http.get<Document>(`/documents/${enc(id)}`),
  update: (id: ID, patch: DocumentPatch) => http.patch<Document>(`/documents/${enc(id)}`, patch),
  remove: (id: ID) => http.delete(`/documents/${enc(id)}`),
  restore: (id: ID) => http.post<Document>(`/documents/${enc(id)}/restore`),
  reprocess: (id: ID) => http.post<Document>(`/documents/${enc(id)}/reprocess`),
  bulk: (body: BulkRequest) => http.post<{ updated: number }>('/documents/bulk', body),
  content: (id: ID) => http.get<{ text: string }>(`/documents/${enc(id)}/content`),
  trash: () => http.get<Items<Document>>('/trash'),
  purge: (id: ID) => http.delete(`/trash/${enc(id)}`),
  emptyTrash: () => http.delete('/trash'),
  thumbnailUrl: (id: ID, version?: string) => apiUrl(`/documents/${enc(id)}/thumbnail`, { v: version }),
  previewUrl: (id: ID) => apiUrl(`/documents/${enc(id)}/preview`),
  downloadUrl: (id: ID, original = false) => apiUrl(`/documents/${enc(id)}/download`, { original }),
  pages: (id: ID) => http.get<Items<DocPage>>(`/documents/${enc(id)}/pages`),
  arrange: (id: ID, body: { pages?: { source: number; rotate?: number }[]; splitAt?: number[]; reason?: string }) =>
    http.post<Items<Document>>(`/documents/${enc(id)}/pages`, body),
  pageThumbnailUrl: (id: ID, n: number) => apiUrl(`/documents/${enc(id)}/pages/${n}/thumbnail`),
  split: (id: ID, starts: number[]) => http.post<Items<Document>>(`/documents/${enc(id)}/split`, { starts }),
  merge: (ids: ID[]) => http.post<Document>('/documents/merge', { ids }),
  collate: (frontId: ID, backId: ID) => http.post<Document>('/documents/collate', { frontId, backId }),
  versions: (id: ID) => http.get<Items<DocVersion>>(`/documents/${enc(id)}/versions`),
  versionDownloadUrl: (id: ID, version: number) => apiUrl(`/documents/${enc(id)}/versions/${version}/download`),
  restoreVersion: (id: ID, version: number) => http.post<Document>(`/documents/${enc(id)}/versions/${version}/restore`),
  relations: (id: ID) => http.get<Items<Relation>>(`/documents/${enc(id)}/relations`),
  addRelation: (id: ID, body: { documentId: ID; type: string }) => http.post<{ id: ID }>(`/documents/${enc(id)}/relations`, body),
  removeRelation: (id: ID, relId: ID) => http.delete(`/documents/${enc(id)}/relations/${enc(relId)}`),
  ignoreDuplicate: (id: ID, otherId?: ID) => http.post<void>(`/documents/${enc(id)}/duplicates/ignore`, { otherId }),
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
    http.get<SearchResult>('/search', { query: { spaceId: activeSpaceFilter(), ...params }, signal }),
}

export const stats = {
  get: () => http.get<Stats>('/stats'),
}

export const system = {
  status: () => http.get<SystemStatus>('/system/status'),
  settings: () => http.get<Settings>('/settings'),
  updateSettings: (patch: Settings) => http.patch<Settings>('/settings', patch),
  pdfPasswords: () => http.get<{ passwords: string[] }>('/settings/pdf-passwords'),
  setPdfPasswords: (passwords: string[]) => http.put<{ passwords: string[] }>('/settings/pdf-passwords', { passwords }),
  exportConfig: (sections?: string[]) => http.get<ConfigDocument>('/settings/export', { query: sections?.length ? { section: sections } : undefined }),
  importConfig: (body: ConfigDocument) =>
    http.post<{ results: Record<string, { created: number; updated: number; skipped: number; warnings?: string[] }> }>(
      '/settings/import',
      body,
    ),
}

export const fields = {
  list: () => http.get<Items<FieldDefinition>>('/fields'),
  create: (body: { name: string; type: string; key?: string; description?: string; options?: FieldDefinition['options'] }) =>
    http.post<FieldDefinition>('/fields', body),
  update: (id: ID, body: Partial<Pick<FieldDefinition, 'name' | 'description' | 'options'>>) =>
    http.patch<FieldDefinition>(`/fields/${enc(id)}`, body),
  remove: (id: ID) => http.delete(`/fields/${enc(id)}`),
  forKind: (kindId: ID) => http.get<Items<KindField>>(`/document-types/${enc(kindId)}/fields`),
  setForKind: (kindId: ID, list: { fieldId: ID; required: boolean; position: number }[]) =>
    http.put<Items<KindField>>(`/document-types/${enc(kindId)}/fields`, { fields: list }),
}

export const entities = {
  list: () => http.get<Items<Entity>>('/entities'),
  create: (body: { name: string; type?: EntityType; color?: string; relationship?: string }) => http.post<Entity>('/entities', body),
  update: (id: ID, body: { name?: string; type?: EntityType; color?: string; relationship?: string }) =>
    http.patch<Entity>(`/entities/${enc(id)}`, body),
  remove: (id: ID) => http.delete(`/entities/${enc(id)}`),
}

export const savedViews = {
  list: (counts = false) => http.get<Items<SavedView>>('/saved-views', { query: counts ? { counts: true } : undefined }),
  create: (body: Partial<SavedView> & { name: string; query: string }) => http.post<SavedView>('/saved-views', body),
  update: (id: ID, body: Partial<SavedView>) => http.patch<SavedView>(`/saved-views/${enc(id)}`, body),
  remove: (id: ID) => http.delete(`/saved-views/${enc(id)}`),
}

export const duplicates = {
  list: () => http.get<{ items: DuplicatePair[]; nextCursor: string | null; total: number }>('/duplicates'),
}

export const jobs = {
  list: (query?: { status?: string; type?: string; documentId?: ID; limit?: number; offset?: number }) =>
    http.get<{ items: JobInfo[]; total: number }>('/jobs', { query }),
  retry: (id: ID) => http.post<JobInfo>(`/jobs/${enc(id)}/retry`),
  recover: () => http.post<{ requeued: number }>('/jobs/recover'),
  remove: (id: ID) => http.delete(`/jobs/${enc(id)}`),
  setPriority: (id: ID, priority: number) => http.patch<JobInfo>(`/jobs/${enc(id)}`, { priority }),
}
