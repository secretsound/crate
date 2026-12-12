import { http } from './client'
import type { ID, Items, PaperStatus } from './types'

const enc = encodeURIComponent

// ---- physical locations and archive numbers

export interface PhysicalLocation {
  id: ID
  name: string
  documentCount: number
  createdAt: string
}

export const locations = {
  list: (q = '') => http.get<Items<PhysicalLocation>>('/locations', { query: { q } }),
  create: (name: string) => http.post<PhysicalLocation>('/locations', { name }),
  rename: (id: ID, name: string) => http.patch<PhysicalLocation>(`/locations/${enc(id)}`, { name }),
  remove: (id: ID) => http.delete(`/locations/${enc(id)}`),
}

export const asn = {
  next: () => http.get<{ asn: number }>('/asn/next'),
  free: (from = 1, limit = 100) => http.get<Items<number>>('/asn/free', { query: { from, limit } }),
  resolve: (n: number) => http.get<{ id: ID; title: string; asn: number }>(`/asn/${n}`),
}

// ---- cover sheets

export interface CoverSheet {
  id: ID
  token: string
  /** The text encoded in the QR code, `CRATE-COVER:<token>`. */
  payload: string
  name: string
  folderId: ID | null
  documentTypeId: ID | null
  tagIds: ID[]
  entityIds: ID[]
  location: string
  oneTime: boolean
  useCount: number
  usedAt: string | null
  expiresAt: string | null
  status: 'active' | 'used' | 'expired' | string
  createdAt: string
}

export interface CoverSheetWrite {
  name: string
  folderId?: ID | null
  documentTypeId?: ID | null
  tagIds?: ID[]
  entityIds?: ID[]
  location?: string
  oneTime?: boolean
  expiresInDays?: number
}

export const coverSheets = {
  list: () => http.get<Items<CoverSheet>>('/cover-sheets'),
  create: (body: CoverSheetWrite) => http.post<CoverSheet>('/cover-sheets', body),
  remove: (id: ID) => http.delete(`/cover-sheets/${enc(id)}`),
}

// ---- retention

export type RetentionAction = 'trash' | 'review' | 'notify'
export type RetentionBasis = 'documentDate' | 'added'

export interface RetentionPolicy {
  id: ID
  kindId: ID
  kindName: string
  keepYears: number
  basis: RetentionBasis
  action: RetentionAction
  paperDefault: PaperStatus | ''
  note: string
  createdAt: string
  updatedAt: string
}

export interface RetentionPolicyWrite {
  keepYears: number
  basis: RetentionBasis
  action: RetentionAction
  paperDefault: PaperStatus | ''
  note?: string
}

export interface RetentionPresetRule {
  kind: string
  keepYears: number
  basis: RetentionBasis
  action: RetentionAction
  paper: PaperStatus | ''
  note: string
}

export interface RetentionPreset {
  id: string
  name: string
  disclaimer: string
  rules: RetentionPresetRule[]
}

export interface RetentionKindPreview {
  policyId: ID
  kindId: ID
  kindName: string
  keepYears: number
  basis: RetentionBasis
  action: RetentionAction
  count: number
}

export interface RetentionItem {
  documentId: ID
  title: string
  kindId: ID
  kindName: string
  policyId: ID
  action: RetentionAction
  basisDate: string
  dueOn: string
  keepYears: number
}

export interface RetentionRunResult {
  at: string
  trashed: number
  reviewed: number
  notified: number
  failed: number
  more: boolean
}

export interface RetentionPreview {
  enabled: boolean
  total: number
  kinds: RetentionKindPreview[]
  items: RetentionItem[]
  truncated: boolean
  lastRun?: RetentionRunResult
}

export interface RetentionSettings {
  enabled: boolean
  lastRun: RetentionRunResult | null
  lowResource: boolean
  disclaimer: string
}

export interface RetentionFlag {
  documentId: ID
  title: string
  kindName: string
  action: RetentionAction
  dueOn: string
  flaggedAt: string
}

export const retention = {
  policies: () => http.get<Items<RetentionPolicy>>('/retention/policies'),
  putPolicy: (kindId: ID, body: RetentionPolicyWrite) => http.put<RetentionPolicy>(`/retention/policies/${enc(kindId)}`, body),
  removePolicy: (kindId: ID) => http.delete(`/retention/policies/${enc(kindId)}`),
  presets: () => http.get<Items<RetentionPreset>>('/retention/presets'),
  applyPreset: (id: string, overwrite = false) =>
    http.post<{ created: number; updated: number; skipped: number; kindsCreated: number }>(`/retention/presets/${enc(id)}/apply`, { overwrite }),
  preview: () => http.get<RetentionPreview>('/retention/preview'),
  settings: () => http.get<RetentionSettings>('/retention/settings'),
  setEnabled: (enabled: boolean, confirm: boolean) => http.put<{ enabled: boolean; lastRun: RetentionRunResult | null }>('/retention/settings', { enabled, confirm }),
  run: () => http.post<RetentionRunResult>('/retention/run'),
  flags: () => http.get<Items<RetentionFlag>>('/retention/flags'),
  keepFlag: (documentId: ID) => http.post<void>(`/retention/flags/${enc(documentId)}/keep`),
}

// ---- network scanners (eSCL / AirScan)

export interface ScannerInputCaps {
  minWidth: number
  maxWidth: number
  minHeight: number
  maxHeight: number
  colorModes: string[]
  resolutions: number[]
  formats: string[]
}

export interface ScannerCapabilities {
  version: string
  makeAndModel: string
  platen: ScannerInputCaps | null
  feeder: ScannerInputCaps | null
  feederDuplex: ScannerInputCaps | null
}

export interface ScanProfile {
  id: ID
  scannerId: ID
  name: string
  source: 'flatbed' | 'adf'
  duplex: boolean
  dpi: number
  colorMode: 'color' | 'gray' | 'bw'
  format: 'pdf' | 'jpeg'
  folderId: ID | null
  documentTypeId: ID | null
  tagIds: ID[]
  entityIds: ID[]
}

export type ScanProfileWrite = Omit<ScanProfile, 'id'>

export interface NetworkScanner {
  id: ID
  name: string
  address: string
  capabilities: ScannerCapabilities | null
  profiles: ScanProfile[]
  busy: boolean
}

export interface FoundScanner {
  name: string
  model?: string
  address: string
}

export type ScanState = 'starting' | 'scanning' | 'flip' | 'processing' | 'done' | 'failed' | 'canceled'

export interface ScanJob {
  id: ID
  scannerId: ID
  scannerName: string
  profileId: ID
  profileName: string
  state: ScanState
  message: string
  pages: number
  documentIds: ID[]
  error?: string
  startedAt: string
  finishedAt: string | null
}

export const scanners = {
  list: () => http.get<Items<NetworkScanner>>('/scanners'),
  discover: (seconds = 3) => http.get<Items<FoundScanner> & { error?: string }>('/scanners/discover', { query: { seconds } }),
  probe: (address: string) => http.post<{ address: string; capabilities: ScannerCapabilities }>('/scanners/probe', { address }),
  create: (body: { name?: string; address: string }) => http.post<NetworkScanner>('/scanners', body),
  rename: (id: ID, name: string) => http.patch<NetworkScanner>(`/scanners/${enc(id)}`, { name }),
  refresh: (id: ID) => http.post<NetworkScanner>(`/scanners/${enc(id)}/refresh`),
  remove: (id: ID) => http.delete(`/scanners/${enc(id)}`),
  status: (id: ID) => http.get<{ online: boolean; state?: string; adfState?: string; error?: string }>(`/scanners/${enc(id)}/status`),
  createProfile: (body: ScanProfileWrite) => http.post<ScanProfile>('/scan-profiles', body),
  updateProfile: (id: ID, body: ScanProfileWrite) => http.patch<ScanProfile>(`/scan-profiles/${enc(id)}`, body),
  removeProfile: (id: ID) => http.delete(`/scan-profiles/${enc(id)}`),
  start: (profileId: ID) => http.post<ScanJob>('/scans', { profileId }),
  job: (id: ID) => http.get<ScanJob>(`/scans/${enc(id)}`),
  jobs: () => http.get<Items<ScanJob>>('/scans'),
  cancel: (id: ID) => http.post<ScanJob>(`/scans/${enc(id)}/cancel`),
  continue: (id: ID) => http.post<ScanJob>(`/scans/${enc(id)}/continue`),
}

// ---- Telegram bot

export interface TelegramConfig {
  enabled: boolean
  hasToken: boolean
  botUsername: string
  lastError: string
  updatedAt: string
}

export interface TelegramAllowed {
  id: ID
  telegramId: number
  label: string
  userId: ID
  username: string
  createdAt: string
}

export interface TelegramState {
  config: TelegramConfig
  allowed: TelegramAllowed[]
}

export const telegram = {
  get: () => http.get<TelegramState>('/sources/telegram'),
  put: (body: { token?: string; enabled?: boolean }) => http.put<TelegramState>('/sources/telegram', body),
  clearToken: () => http.delete<TelegramState>('/sources/telegram/token'),
  addAllowed: (body: { telegramId: number; label: string; userId: ID }) => http.post<TelegramAllowed>('/sources/telegram/allowed', body),
  removeAllowed: (id: ID) => http.delete(`/sources/telegram/allowed/${enc(id)}`),
}

// ---- scan to folder

export interface ScanToFolderInfo {
  consume: { enabled: boolean; dir: string; subdirsAsFolders: boolean }
  smb: { share: string; port: number; composeFile: string }
  webdav: { path: string; scannerReady: boolean; username: string }
  ftp: { enabled: boolean; port: number; publicHost: string; listening: boolean; username: string; hasPassword: boolean }
}

export const scanToFolder = {
  info: () => http.get<ScanToFolderInfo>('/sources/scan-to-folder'),
}
