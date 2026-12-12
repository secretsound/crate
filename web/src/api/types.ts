export type ID = string

export type Role = 'admin' | 'member'

export interface User {
  id: ID
  username: string
  displayName: string
  email: string
  role: Role
  createdAt: string
}

export interface SetupStatus {
  needsSetup: boolean
  version: string
}

export interface SetupRequest {
  username: string
  password: string
  displayName?: string
  email?: string
}

export interface CreateUserRequest extends SetupRequest {
  role?: Role
}

export interface ApiToken {
  id: ID
  name: string
  /** First characters of the token, for recognizing it later. */
  prefix: string
  createdAt: string
  lastUsedAt: string | null
  expiresAt: string | null
  /** MCP scope. Existing tokens are read-only until recreated. */
  scope?: 'read' | 'write'
}

/** Returned once on creation; `token` is never shown again. */
export type CreatedApiToken = ApiToken & { token: string }

export interface LoginRequest {
  username: string
  password: string
}

export type DocumentStatus = 'pending' | 'processing' | 'ready' | 'failed'

export interface Document {
  id: ID
  title: string
  originalFilename: string
  mimeType: string
  size: number
  pageCount: number | null
  checksum: string
  status: DocumentStatus
  error: string | null
  folderId: ID | null
  correspondentId: ID | null
  documentTypeId: ID | null
  tagIds: ID[]
  asn: number | null
  documentDate: string | null
  createdAt: string
  updatedAt: string
  hasArchive: boolean
  notes: string
  needsReview?: boolean
  /** Custom field values keyed by field id. */
  fields?: Record<string, unknown>
  /** When set, suggestions, embeddings, and chat skip this document. */
  excludeFromAi?: boolean
}

export type UploadedDocument = Document & { duplicate?: boolean }

export type DocumentSort = 'createdAt' | '-createdAt' | 'title' | '-title' | 'documentDate' | '-documentDate'

export interface DocumentListParams {
  folderId?: ID
  unfiled?: boolean
  /** No folder and no tags (matches Stats.inbox). */
  inbox?: boolean
  tagId?: ID
  correspondentId?: ID
  documentTypeId?: ID
  status?: DocumentStatus
  sort?: DocumentSort
  cursor?: string
  limit?: number
}

export interface DocumentList {
  items: Document[]
  nextCursor: string | null
  total: number
}

export interface DocumentPatch {
  title?: string
  folderId?: ID | null
  correspondentId?: ID | null
  documentTypeId?: ID | null
  tagIds?: ID[]
  documentDate?: string | null
  asn?: number | null
  notes?: string | null
  needsReview?: boolean
  /** Field id to a JSON value. Null clears the value. */
  fields?: Record<string, unknown>
  excludeFromAi?: boolean
}

export type BulkAction = 'delete' | 'move' | 'addTags' | 'removeTags' | 'setCorrespondent' | 'setDocumentType'

export interface BulkRequest {
  ids: ID[]
  action: BulkAction
  folderId?: ID | null
  tagIds?: ID[]
  correspondentId?: ID | null
  documentTypeId?: ID | null
}

export interface Folder {
  id: ID
  name: string
  parentId: ID | null
  path: string
  documentCount: number
  createdAt: string
}

export interface Tag {
  id: ID
  name: string
  color: string
  parentId: ID | null
  documentCount: number
}

export interface Correspondent {
  id: ID
  name: string
  documentCount: number
}

export interface DocumentType {
  id: ID
  name: string
  documentCount: number
}

export interface SearchParams {
  q: string
  limit?: number
  folderId?: ID
  tagId?: ID
  mode?: 'keyword' | 'semantic' | 'hybrid'
}

export interface SearchHit {
  document: Document
  snippet: string
}

export interface SearchResult {
  items: SearchHit[]
  total: number
  mode?: 'keyword' | 'semantic' | 'hybrid'
}

export interface Stats {
  documents: number
  inbox: number
  processing: number
  storageBytes: number
  tags: number
  folders: number
}

export interface SystemStatus {
  version: string
  database: string
  ocrAvailable: boolean
  thumbnailerAvailable: boolean
  queue: { pending: number; running: number; failed: number }
  lowResource: boolean
}

export type JobStage = 'queued' | 'extracting' | 'ocr' | 'thumbnail' | 'indexing' | 'done' | 'failed'

export interface JobEvent {
  jobId: ID
  documentId: ID
  filename: string
  stage: JobStage
  progress: number
  error?: string
}

export interface DocumentEvent {
  type: 'created' | 'updated' | 'deleted'
  id: ID
}

export type Settings = Record<string, unknown>

export interface Items<T> {
  items: T[]
}

export interface ApiErrorBody {
  error: { code: string; message: string }
}

export type FieldType = 'text' | 'longtext' | 'number' | 'money' | 'date' | 'boolean' | 'url' | 'select' | 'multiselect' | 'document' | 'person'

export interface FieldDefinition {
  id: ID
  name: string
  key: string
  type: FieldType
  options?: { choices?: string[]; currency?: string }
  description?: string
}
