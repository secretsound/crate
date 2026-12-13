import { http } from './client'
import type { Document, ID, Items } from './types'

const enc = encodeURIComponent

export interface EmailPreset {
  id: string
  name: string
  host: string
  port: number
  security: string
  help: string
}

export interface EmailRule {
  id?: ID
  name: string
  folder: string
  consume: 'attachments' | 'email' | 'both' | string
  enabled?: boolean
}

export interface EmailAccount {
  id: ID
  name: string
  enabled: boolean
  hasPassword: boolean
  host: string
  port: number
  security: string
  username: string
  authType: string
  pollMinutes: number
  preset: string
  rules: EmailRule[]
  createdAt: string
  updatedAt: string
}

export interface EmailWrite {
  name: string
  enabled: boolean
  host: string
  port: number
  security: string
  username: string
  authType?: string
  pollMinutes?: number
  preset?: string
  password?: string
  rules?: EmailRule[]
}

export interface CloudField {
  key: string
  label: string
  type: string
  required: boolean
  secret: boolean
  default?: string
  options?: string[]
  help?: string
}

export interface CloudProvider {
  id: string
  name: string
  backend: string
  oauth: boolean
  builtinClient: boolean
  fields: CloudField[]
}

export interface CloudSource {
  id: ID
  name: string
  provider: string
  enabled: boolean
  connected: boolean
  remotePath: string
  mode: string
  intervalMinutes: number
  mapFolders: boolean
  postAction: string
  createdAt: string
  updatedAt: string
}

export interface CloudWrite {
  name: string
  provider: string
  enabled: boolean
  remotePath?: string
  mode?: string
  postAction?: string
  intervalMinutes?: number
  secrets?: Record<string, string>
  options?: Record<string, string>
}

export interface OAuthStart {
  authUrl: string
  state: string
  flow: 'redirect' | 'paste' | string
  redirectUrl: string
}

export interface SourceRun {
  id: ID
  sourceType: string
  sourceId: ID
  status: string
  imported: number
  skipped: number
  failed: number
  message: string
  startedAt: string
  finishedAt?: string | null
}

export interface SourcesStatus {
  oauthCallbackPath: string
  email: { accounts: number; enabled: number }
  cloud: { sources: number; connected: number }
  webdav: { path: string; scannerReady: boolean; username: string }
  ftp: { enabled: boolean; port: number; publicHost: string; listening: boolean; username: string; hasPassword: boolean }
  fileRequests: { active: number }
  barcodes: { enabled: boolean; rasterAvailable: boolean }
  runs: SourceRun[]
}

export interface SourceSettingsPatch {
  scannerUsername?: string
  scannerPassword?: string
  ftpEnabled?: boolean
  ftpPort?: number
  ftpPublicHost?: string
  barcodesEnabled?: boolean
}

export interface FileRequest {
  id: ID
  token: string
  title: string
  message: string
  folderId: ID | null
  tagIds: ID[]
  hasPassword: boolean
  expiresAt: string | null
  maxFiles: number
  maxFileMb: number
  enabled: boolean
  uploadCount: number
  url: string
  createdAt: string
  updatedAt: string
}

export interface FileRequestWrite {
  title: string
  message?: string
  folderId?: ID | null
  tagIds?: ID[]
  expiresAt?: string | null
  maxFiles?: number
  maxFileMb?: number
  enabled?: boolean
  password?: string
}

export interface PublicRequest {
  title: string
  message: string
  requiresPassword: boolean
  expired: boolean
  closed: boolean
  maxFileMb: number
  remaining: number | null
}

export type FolderPostAction = 'keep' | 'move' | 'delete'

export interface FolderSource {
  id: ID
  name: string
  path: string
  enabled: boolean
  builtin: boolean
  pathLocked: boolean
  pollSeconds: number
  subdirsAsFolders: boolean
  postAction: FolderPostAction
  pattern: string
  minAgeSeconds: number
  folderId?: ID | null
  documentTypeId?: ID | null
  tagIds: ID[]
  entityIds: ID[]
  ownerId?: ID | null
  spaceId?: ID | null
  createdAt: string
  updatedAt: string
  lastRun?: SourceRun | null
  totalImported?: number
  running?: boolean
}

export interface FolderWrite {
  name?: string
  path?: string
  enabled?: boolean
  pollSeconds?: number
  subdirsAsFolders?: boolean
  postAction?: FolderPostAction
  pattern?: string
  minAgeSeconds?: number
  folderId?: ID | null
  documentTypeId?: ID | null
  tagIds?: ID[]
  entityIds?: ID[]
  ownerId?: ID | null
  spaceId?: ID | null
}

export const sources = {
  status: () => http.get<SourcesStatus>('/sources/status'),
  updateSettings: (body: SourceSettingsPatch) => http.patch<SourcesStatus>('/sources/settings', body),
  email: {
    presets: () => http.get<Items<EmailPreset>>('/sources/email/presets'),
    list: () => http.get<Items<EmailAccount>>('/sources/email/accounts'),
    create: (body: EmailWrite) => http.post<EmailAccount>('/sources/email/accounts', body),
    update: (id: ID, body: EmailWrite) => http.patch<EmailAccount>(`/sources/email/accounts/${enc(id)}`, body),
    remove: (id: ID) => http.delete(`/sources/email/accounts/${enc(id)}`),
    run: (id: ID) => http.post<SourceRun>(`/sources/email/accounts/${enc(id)}/run`),
  },
  cloud: {
    providers: () => http.get<Items<CloudProvider>>('/sources/cloud/providers'),
    list: () => http.get<Items<CloudSource>>('/sources/cloud'),
    create: (body: CloudWrite) => http.post<CloudSource>('/sources/cloud', body),
    update: (id: ID, body: CloudWrite) => http.patch<CloudSource>(`/sources/cloud/${enc(id)}`, body),
    remove: (id: ID) => http.delete(`/sources/cloud/${enc(id)}`),
    run: (id: ID) => http.post<SourceRun>(`/sources/cloud/${enc(id)}/run`),
    startOAuth: (id: ID, body: { redirectUrl?: string; clientId?: string; clientSecret?: string }) =>
      http.post<OAuthStart>(`/sources/cloud/${enc(id)}/oauth/start`, body),
    completeOAuth: (id: ID, url: string) => http.post<CloudSource>(`/sources/cloud/${enc(id)}/oauth/complete`, { url }),
    takeout: (body: FormData) => http.post<SourceRun>('/sources/takeout', body),
  },
  requests: {
    list: () => http.get<Items<FileRequest>>('/file-requests'),
    create: (body: FileRequestWrite) => http.post<FileRequest>('/file-requests', body),
    update: (id: ID, body: FileRequestWrite) => http.patch<FileRequest>(`/file-requests/${enc(id)}`, body),
    remove: (id: ID) => http.delete(`/file-requests/${enc(id)}`),
    public: (token: string) => http.get<PublicRequest>(`/file-requests/public/${enc(token)}`),
    upload: (token: string, body: FormData) => http.post<Document>(`/file-requests/public/${enc(token)}`, body),
  },
  folders: {
    list: () => http.get<Items<FolderSource>>('/sources/folders'),
    create: (body: FolderWrite) => http.post<FolderSource>('/sources/folders', body),
    update: (id: ID, body: FolderWrite) => http.patch<FolderSource>(`/sources/folders/${enc(id)}`, body),
    remove: (id: ID) => http.delete(`/sources/folders/${enc(id)}`),
    check: (body: { path: string; postAction?: string }) => http.post<{ ok: boolean; path: string }>('/sources/folders/check', body),
    run: (id: ID) => http.post<SourceRun>(`/sources/folders/${enc(id)}/run`),
  },
}
