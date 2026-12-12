import { apiUrl, http } from './client'
import type { ID, Items } from './types'

const enc = encodeURIComponent

export type FamilyRole = 'owner' | 'adult' | 'teen' | 'guest'
export type Sensitivity = 'normal' | 'sensitive' | 'secret'
export type SpaceKind = 'personal' | 'household' | 'custom'
export type SpaceRole = 'viewer' | 'editor' | 'manager'

// ---- active space (the switcher)

let activeSpace: ID | null = null

/** The space chosen in the switcher; list, search and upload calls default to it. */
export function setActiveSpaceFilter(id: ID | null | undefined) {
  activeSpace = id ?? null
}

export function activeSpaceFilter(): ID | null {
  return activeSpace
}

// ---- spaces

export interface SpaceMember {
  userId: ID
  username: string
  displayName: string
  role: SpaceRole
}

export interface Space {
  id: ID
  name: string
  kind: SpaceKind
  ownerUserId: ID | null
  asnPrefix: string
  color: string
  createdAt: string
  role?: SpaceRole
  documentCount: number
  members?: SpaceMember[]
}

export interface DirectoryUser {
  id: ID
  username: string
  displayName: string
  familyRole: FamilyRole
}

export interface SpaceList extends Items<Space> {
  activeSpaceId: ID | null
}

export const spaces = {
  list: (all = false) => http.get<SpaceList>('/spaces', { query: all ? { all: true } : undefined }),
  create: (body: { name: string; asnPrefix?: string; color?: string }) => http.post<Space>('/spaces', body),
  update: (id: ID, body: { name?: string; asnPrefix?: string; color?: string }) => http.patch<Space>(`/spaces/${enc(id)}`, body),
  remove: (id: ID, moveTo?: ID) => http.delete(`/spaces/${enc(id)}`, { query: { moveTo } }),
  setMember: (id: ID, userId: ID, role: SpaceRole) => http.put<void>(`/spaces/${enc(id)}/members/${enc(userId)}`, { role }),
  removeMember: (id: ID, userId: ID) => http.delete(`/spaces/${enc(id)}/members/${enc(userId)}`),
  directory: () => http.get<Items<DirectoryUser>>('/directory/users'),
  setActive: (spaceId: ID | null) => http.put<void>('/auth/active-space', { spaceId }),
  setTaxonomySpace: (table: string, id: ID, spaceId: ID | null) => http.post<void>(`/taxonomy/${enc(table)}/${enc(id)}/space`, { spaceId }),
}

export interface SourceAccess {
  ownerId: ID | null
  spaceId: ID | null
}

/** Owner and space for sources without their own record (consume, webdav, ftp, ...). */
export interface SourceDefault {
  ownerId?: ID
  spaceId?: ID
}

export const sourceAccess = {
  get: (kind: string, id: ID) => http.get<SourceAccess>(`/access/sources/${enc(kind)}/${enc(id)}`),
  put: (kind: string, id: ID, body: Partial<SourceAccess>) => http.put<SourceAccess>(`/access/sources/${enc(kind)}/${enc(id)}`, body),
  defaults: () => http.get<{ items: Record<string, SourceDefault> }>('/access/source-defaults'),
  setDefaults: (body: Record<string, SourceDefault>) => http.put<{ items: Record<string, SourceDefault> }>('/access/source-defaults', body),
}

// ---- re-authentication and passkeys

export interface Passkey {
  id: ID
  name: string
  createdAt: string
  lastUsedAt: string | null
}

export const reauth = {
  password: (password: string) => http.post<{ validUntil: string }>('/auth/reauth', { password }, { silent401: true }),
}

export const passkeys = {
  list: () => http.get<Items<Passkey>>('/auth/passkeys'),
  remove: (id: ID) => http.delete(`/auth/passkeys/${enc(id)}`),
  registerBegin: () => http.post<{ options: { publicKey: Record<string, unknown> }; session: string }>('/auth/passkeys/register/begin'),
  registerFinish: (session: string, name: string, credential: unknown) =>
    http.post<Passkey>('/auth/passkeys/register/finish', credential, { query: { session, name } }),
  reauthBegin: () => http.post<{ options: { publicKey: Record<string, unknown> }; session: string }>('/auth/passkeys/reauth/begin'),
  reauthFinish: (session: string, credential: unknown) =>
    http.post<{ validUntil: string }>('/auth/passkeys/reauth/finish', credential, { query: { session } }),
  loginBegin: () => http.post<{ options: { publicKey: Record<string, unknown> }; session: string }>('/public/passkey/login/begin', undefined, { silent401: true }),
  loginFinish: (session: string, credential: unknown) =>
    http.post<import('./types').User>('/public/passkey/login/finish', credential, { query: { session }, silent401: true }),
}

// ---- share links

export type ShareKind = 'document' | 'folder' | 'selection'
export type ShareStatus = 'active' | 'expired' | 'revoked' | 'used_up'

export interface ShareLink {
  id: ID
  token: string
  kind: ShareKind
  title: string
  documentId: ID | null
  folderId: ID | null
  hasPassword: boolean
  allowDownload: boolean
  maxViews: number
  viewCount: number
  lastViewedAt: string | null
  expiresAt: string | null
  revokedAt: string | null
  createdByName: string
  createdAt: string
  itemCount: number
  status: ShareStatus
  path: string
  documentTitle?: string
}

export interface CreateShare {
  kind: ShareKind
  documentId?: ID
  folderId?: ID
  documentIds?: ID[]
  title?: string
  expiresIn: '1h' | '1d' | '7d' | '30d' | 'custom' | 'never'
  expiresAt?: string
  password?: string
  allowDownload: boolean
  maxViews?: number
  confirmSensitive?: boolean
}

export interface PublicShareDoc {
  id: ID
  title: string
  mimeType: string
  pageCount: number | null
  createdAt: string
  protected: boolean
}

export interface PublicShare {
  title: string
  kind: ShareKind
  requiresPassword: boolean
  allowDownload: boolean
  expiresAt: string | null
  documents?: PublicShareDoc[]
  unlocked?: boolean
}

export const shares = {
  list: (query?: { documentId?: ID; all?: boolean }) => http.get<Items<ShareLink>>('/shares', { query }),
  create: (body: CreateShare) => http.post<ShareLink>('/shares', body),
  revoke: (id: ID, permanent = false) => http.delete(`/shares/${enc(id)}`, { query: { permanent } }),
  publicInfo: (token: string) => http.get<PublicShare>(`/public/shares/${enc(token)}`, { silent401: true }),
  publicOpen: (token: string, password?: string) =>
    http.post<PublicShare>(`/public/shares/${enc(token)}/open`, { password: password ?? '' }, { silent401: true }),
  publicFileUrl: (token: string, docId: ID, kind: 'thumbnail' | 'preview' | 'download') =>
    apiUrl(`/public/shares/${enc(token)}/documents/${enc(docId)}/${kind}`),
}

// ---- guests and access receipts

export interface GrantRow {
  kind: 'document' | 'folder' | 'tag'
  targetId: ID
  level: string
  targetName?: string
}

export interface Guest {
  userId: ID
  email: string
  name: string
  note: string
  accessExpiresAt: string
  revokedAt: string | null
  createdAt: string
  status: 'active' | 'expired' | 'revoked'
  grants: GrantRow[]
  receiptCount: number
  lastAccessedAt: string | null
}

export interface GuestLinkResult {
  guest?: Guest
  path: string
  url?: string
  linkExpiresAt: string
  emailed: boolean
  canEmail: boolean
}

export interface AccessReceipt {
  id: ID
  guestUserId: ID
  guestName: string
  documentId: ID | null
  documentTitle: string
  action: string
  ip: string
  userAgent: string
  createdAt: string
}

export interface InviteGuest {
  email: string
  name?: string
  note?: string
  days?: number
  grants: { kind: GrantRow['kind']; targetId: ID }[]
  sendEmail?: boolean
}

export const guests = {
  list: () => http.get<Items<Guest>>('/guests'),
  invite: (body: InviteGuest) => http.post<GuestLinkResult>('/guests', body),
  extend: (id: ID, expiresAt: string) => http.patch<void>(`/guests/${enc(id)}`, { expiresAt }),
  revoke: (id: ID) => http.delete(`/guests/${enc(id)}`),
  newLink: (id: ID, sendEmail = false) => http.post<GuestLinkResult>(`/guests/${enc(id)}/link`, { sendEmail }),
  receipts: (id: ID) => http.get<Items<AccessReceipt>>(`/guests/${enc(id)}/receipts`),
  login: (token: string) => http.post<import('./types').User>('/public/guest-login', { token }, { silent401: true }),
}

// ---- audit

export interface AuditEntry {
  id: ID
  userId: ID | null
  userName: string
  action: string
  entityType: string
  entityId: ID
  documentId: ID | null
  data: Record<string, unknown> | null
  ip: string
  userAgent: string
  createdAt: string
}

export interface AuditQuery {
  documentId?: ID
  userId?: ID
  action?: string
  from?: string
  to?: string
  limit?: number
  offset?: number
}

export const audit = {
  list: (query: AuditQuery = {}) => http.get<{ items: AuditEntry[]; total: number }>('/audit', { query: { ...query } }),
  actions: () => http.get<Items<string>>('/audit/actions'),
  csvUrl: (query: AuditQuery = {}) => apiUrl('/audit', { ...query, limit: undefined, offset: undefined, format: 'csv' }),
  forDocument: (id: ID, limit = 100) =>
    http.get<{ items: AuditEntry[]; total: number }>(`/documents/${enc(id)}/activity`, { query: { limit } }),
}

export const kindDefaults = {
  set: (id: ID, defaultSensitivity: Sensitivity) => http.patch<unknown>(`/document-types/${enc(id)}`, { defaultSensitivity }),
}
