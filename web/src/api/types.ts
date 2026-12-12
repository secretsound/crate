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

/** A user as listed for admins; includes the disabled flag. */
export interface AdminUser extends User {
  disabled?: boolean
}

export interface UserPatch {
  displayName?: string
  email?: string
  role?: Role
  disabled?: boolean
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
  toCorrespondentId?: ID | null
  /** Entities (people, pets, vehicles, ...) the document is about. */
  entityIds?: ID[]
  /** Deprecated alias of entityIds. */
  personIds?: ID[]
  possibleDuplicateOf?: ID | null
  currentVersion?: number
  /** Custom field values keyed by field id. */
  fields?: Record<string, unknown>
  /** Required field ids that still have no value. */
  missingFields?: ID[]
  /** Document that replaced this one. */
  supersededBy?: ID | null
  /** How the document arrived: upload, consume, email, cloud, webdav, ftp, filerequest, or api. */
  source?: string
  sourceDetail?: string
  paymentInfo?: Record<string, unknown> | null
  /** When set, suggestions, embeddings, and chat skip this document. */
  excludeFromAi?: boolean
}

export type UploadedDocument = Document & { duplicate?: boolean }

export type DocumentSort =
  | 'createdAt'
  | '-createdAt'
  | 'title'
  | '-title'
  | 'documentDate'
  | '-documentDate'
  | `field.${string}`
  | `-field.${string}`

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
  needsReview?: boolean
  /** Documents about every listed entity (repeated `entity=`). */
  entity?: ID[]
  /** Inclusive YYYY-MM-DD bounds on the document date, else the upload day. */
  dateFrom?: string
  dateTo?: string
  toCorrespondentId?: ID
  missingFields?: boolean
  hideSuperseded?: boolean
  duplicates?: boolean
  /** Repeated `field=key:op:value` filters. */
  field?: string[]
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
  toCorrespondentId?: ID | null
  needsReview?: boolean
  /** Replaces the document's entity set. */
  entityIds?: ID[]
  /** Field id or key to a JSON value. Null clears the value. */
  fields?: Record<string, unknown>
  excludeFromAi?: boolean
}

export type BulkAction =
  | 'delete'
  | 'move'
  | 'addTags'
  | 'removeTags'
  | 'setCorrespondent'
  | 'setDocumentType'
  | 'addEntities'
  | 'removeEntities'
  | 'setEntities'

export interface BulkRequest {
  ids: ID[]
  action: BulkAction
  folderId?: ID | null
  tagIds?: ID[]
  entityIds?: ID[]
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
  needsReview?: number
  processing: number
  storageBytes: number
  tags: number
  folders: number
}

export type FieldType =
  | 'text'
  | 'longtext'
  | 'number'
  | 'money'
  | 'date'
  | 'boolean'
  | 'url'
  | 'select'
  | 'multiselect'
  | 'document'
  | 'person'

export interface FieldDefinition {
  id: ID
  name: string
  key: string
  type: FieldType
  options?: { choices?: string[]; currency?: string }
  description?: string
  kindIds?: ID[]
  documentCount?: number
  createdAt?: string
}

export interface KindField {
  fieldId: ID
  required: boolean
  position: number
}

export type EntityType = 'person' | 'pet' | 'vehicle' | 'property' | 'organization' | 'other'

/** Anything documents can be about: a person, pet, vehicle, home, organization, ... */
export interface Entity {
  id: ID
  name: string
  type: EntityType
  color: string
  relationship: string
  documentCount?: number
  createdAt?: string
}

/** @deprecated Use Entity. */
export type Person = Entity

export interface DocPage {
  number: number
  width?: number | null
  height?: number | null
  rotation: number
  blank: boolean
  textLength?: number
  hasThumbnail?: boolean
  content?: string
}

export interface DocVersion {
  id: ID
  documentId: ID
  version: number
  mimeType: string
  size: number
  pageCount: number | null
  reason: string
  createdBy?: ID | null
  createdAt: string
  current: boolean
}

export type RelationType = 'pays' | 'supersedes' | 'attachment-of' | 'related'

export interface Relation {
  id: ID
  type: RelationType
  direction: 'outgoing' | 'incoming'
  document: Document
  createdAt: string
}

export interface SavedView {
  id: ID
  name: string
  query: string
  view: string
  icon: string
  showInSidebar: boolean
  pinToDashboard: boolean
  position: number
  ownerId?: ID | null
  createdAt?: string
  updatedAt?: string
  count?: number
}

export interface JobInfo {
  id: ID
  type: string
  status: 'pending' | 'running' | 'done' | 'failed'
  documentId?: ID | null
  documentTitle?: string | null
  attempts: number
  maxAttempts: number
  priority: number
  lastError?: string | null
  runAt: string
  createdAt: string
  updatedAt: string
}

export interface DuplicatePair {
  document: Document
  of: Document | null
}

export interface ConfigDocument {
  format: string
  version: number
  exportedAt?: string
  sections: Record<string, unknown>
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
