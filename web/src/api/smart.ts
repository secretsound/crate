import { http } from './client'
import type { ID, Items } from './types'

const enc = encodeURIComponent

// ---- calendar feeds

export interface CalendarFilters {
  entityIds: ID[]
  kindIds: ID[]
  tagIds: ID[]
}

export interface CalendarFeed {
  id: ID
  name: string
  prefix: string
  filters: CalendarFilters
  createdAt: string
  rotatedAt: string | null
  lastUsedAt: string | null
  /** Only present right after creating or rotating a feed. */
  token?: string
  /** Server-relative `/cal/<token>.ics` path including any base path. */
  path?: string
}

export const calendarFeeds = {
  list: () => http.get<Items<CalendarFeed>>('/calendar/feeds'),
  create: (body: { name: string; filters: CalendarFilters }) => http.post<CalendarFeed>('/calendar/feeds', body),
  update: (id: ID, body: { name: string; filters: CalendarFilters }) => http.patch<CalendarFeed>(`/calendar/feeds/${enc(id)}`, body),
  rotate: (id: ID) => http.post<CalendarFeed>(`/calendar/feeds/${enc(id)}/rotate`),
  remove: (id: ID) => http.delete(`/calendar/feeds/${enc(id)}`),
}

// ---- key facts

export interface Fact {
  label: string
  value: string
  /** Custom field key when the fact mirrors a field. */
  key?: string
}

export type FactsState = 'ready' | 'empty' | 'disabled' | 'unconfigured' | 'excluded'

export interface DocumentFacts {
  state: FactsState
  summary: string
  facts: Fact[]
  model: string
  generatedAt: string | null
  canGenerate: boolean
}

export interface ExtractionField {
  key: string
  label: string
  hint: string
}

export interface KindExtraction {
  kindId: ID
  fields: ExtractionField[]
  prompt: string
}

export const facts = {
  get: (docId: ID) => http.get<DocumentFacts>(`/documents/${enc(docId)}/facts`),
  regenerate: (docId: ID) => http.post<DocumentFacts>(`/documents/${enc(docId)}/facts/regenerate`),
  extraction: (kindId: ID) => http.get<KindExtraction>(`/document-types/${enc(kindId)}/extraction`),
  saveExtraction: (kindId: ID, body: { fields: ExtractionField[]; prompt: string }) =>
    http.put<KindExtraction>(`/document-types/${enc(kindId)}/extraction`, body),
}

// ---- gaps (missing documents)

export type GapState = 'open' | 'snoozed' | 'dismissed' | 'resolved'

/** The structured detection result stored with a gap. */
export interface GapData {
  kind: 'period' | 'renewal'
  /** Month IDs ("2025-03") of the missing slots. */
  periods: string[]
  year: number
  /** How many periods of the series have a document. */
  present: number
  /** Expiry date of a missing renewal. */
  expected: string
  fieldName: string
  lastDocId: string
}

export interface Gap {
  id: ID
  kind: 'period' | 'renewal'
  title: string
  summary: string
  correspondentId: ID | null
  correspondent: string
  kindId: ID | null
  kindName: string
  cadence: 'monthly' | 'quarterly' | 'yearly' | ''
  periodLabel: string
  expectedDate: string | null
  status: GapState
  /** The status that applies now; an expired snooze reads open. */
  state: GapState
  snoozedUntil: string | null
  data: Partial<GapData>
  firstSeenAt: string
  lastSeenAt: string
  resolvedAt: string | null
}

export interface GapList {
  items: Gap[]
  counts: Record<GapState, number>
}

export interface GapScanResult {
  found: number
  new: number
  reopened: number
  resolved: number
}

export const gaps = {
  list: (status: GapState | 'all' = 'open') => http.get<GapList>('/gaps', { query: { status } }),
  scan: () => http.post<GapScanResult>('/gaps/scan'),
  dismiss: (id: ID) => http.post<Gap>(`/gaps/${enc(id)}/dismiss`),
  snooze: (id: ID, days: number) => http.post<Gap>(`/gaps/${enc(id)}/snooze`, { days }),
  reopen: (id: ID) => http.post<Gap>(`/gaps/${enc(id)}/reopen`),
}

// ---- life event checklists

export interface ChecklistRule {
  kind?: string
  tag?: string
  entity?: string
  field?: string
  text?: string
}

export interface ChecklistTemplateItem {
  id: string
  title: string
  description: string
  rule?: ChecklistRule
}

export interface ChecklistTemplate {
  id: string
  name: string
  description: string
  items: ChecklistTemplateItem[]
  languages: string[]
}

export interface ChecklistProgress {
  done: number
  total: number
}

export interface ChecklistDoc {
  id: ID
  title: string
}

export interface ChecklistItem {
  id: ID
  checklistId: ID
  position: number
  title: string
  description: string
  rule: ChecklistRule
  /** Ticked by hand. */
  done: boolean
  doneAt: string | null
  dueDate: string | null
  /** Ticked by hand, by an attached document or by a matching document. */
  complete: boolean
  /** Completed without a manual tick. */
  auto: boolean
  matched: ChecklistDoc[]
  matchedCount: number
  attached: ChecklistDoc[]
}

export interface Checklist {
  id: ID
  name: string
  templateId: string
  description: string
  entityId: ID | null
  entity: string
  dueDate: string | null
  createdAt: string
  updatedAt: string
  progress: ChecklistProgress
  items?: ChecklistItem[]
}

export interface ChecklistBody {
  templateId?: string
  lang?: string
  name?: string
  description?: string
  entityId?: ID | null
  dueDate?: string | null
}

export interface ChecklistItemBody {
  title?: string
  description?: string
  dueDate?: string | null
  done?: boolean
  rule?: ChecklistRule
}

export const checklists = {
  templates: (lang: string) => http.get<Items<ChecklistTemplate>>('/checklist-templates', { query: { lang } }),
  list: () => http.get<Items<Checklist>>('/checklists'),
  get: (id: ID) => http.get<Checklist>(`/checklists/${enc(id)}`),
  create: (body: ChecklistBody) => http.post<Checklist>('/checklists', body),
  update: (id: ID, body: ChecklistBody) => http.patch<Checklist>(`/checklists/${enc(id)}`, body),
  remove: (id: ID) => http.delete(`/checklists/${enc(id)}`),
  addItem: (id: ID, body: ChecklistItemBody) => http.post<Checklist>(`/checklists/${enc(id)}/items`, body),
  updateItem: (id: ID, itemId: ID, body: ChecklistItemBody) => http.patch<Checklist>(`/checklists/${enc(id)}/items/${enc(itemId)}`, body),
  removeItem: (id: ID, itemId: ID) => http.delete<Checklist>(`/checklists/${enc(id)}/items/${enc(itemId)}`),
  attach: (id: ID, itemId: ID, docId: ID) => http.put<Checklist>(`/checklists/${enc(id)}/items/${enc(itemId)}/documents/${enc(docId)}`),
  detach: (id: ID, itemId: ID, docId: ID) => http.delete<Checklist>(`/checklists/${enc(id)}/items/${enc(itemId)}/documents/${enc(docId)}`),
}

// ---- year in review

export interface YearCount {
  name: string
  count: number
}

export interface YearAmount {
  name: string
  amount: number
  count: number
}

export interface YearSpend {
  currency: string
  total: number
  documents: number
  /** January first. */
  byMonth: number[]
  byKind: YearAmount[]
  bySender: YearAmount[]
  byCategory: YearAmount[]
  currencies: { currency: string; amount: number; count: number }[]
}

export interface YearReview {
  year: number
  documentsAdded: number
  /** Documents added per month, January first. */
  byMonth: number[]
  /** 1-12, or 0 when nothing was added. */
  busiestMonth: number
  activeDays: number
  longestStreak: { days: number; from?: string; to?: string }
  topSenders: YearCount[]
  topKinds: YearCount[]
  spend: YearSpend | null
  gapsResolved: number
}

export const yearInReview = {
  get: (year: number) => http.get<YearReview>(`/year-in-review/${year}`),
}

// ---- translations

export type TranslationStatus = 'pending' | 'running' | 'ready' | 'failed'

export interface Translation {
  id: ID
  documentId: ID
  language: string
  /** Only present when a single translation is fetched. */
  content?: string
  status: TranslationStatus
  /** 0-100 while the job runs. */
  progress: number
  error?: string
  model: string
  indexed: boolean
  createdAt: string
  updatedAt: string
}

export type TranslationAvailability = 'available' | 'disabled' | 'unconfigured' | 'excluded'

export interface DocumentTranslations {
  state: TranslationAvailability
  translations: Translation[]
}

export const translations = {
  list: (docId: ID) => http.get<DocumentTranslations>(`/documents/${enc(docId)}/translations`),
  get: (docId: ID, lang: string) => http.get<Translation>(`/documents/${enc(docId)}/translations/${enc(lang)}`),
  start: (docId: ID, language: string) => http.post<Translation>(`/documents/${enc(docId)}/translations`, { language }),
  remove: (docId: ID, lang: string) => http.delete(`/documents/${enc(docId)}/translations/${enc(lang)}`),
}

// ---- version text

export interface VersionText {
  version: number
  /** False when the text of that version was not kept. */
  available: boolean
  text: string
}

export const versionTexts = {
  get: (docId: ID, version: number) => http.get<VersionText>(`/documents/${enc(docId)}/versions/${version}/text`),
}

// ---- personal data (PII) detection and redaction

export type PiiKind = 'ssn' | 'iban' | 'card' | 'phone' | 'email' | 'passport'

/** An area of a page as fractions of its width and height, from the top left. */
export interface PiiBox {
  x: number
  y: number
  w: number
  h: number
}

export interface PiiFinding {
  kind: PiiKind
  /** A masked hint such as "•••• 1111"; the value itself never leaves the server. */
  preview: string
  /** 1-based; 0 when only the extracted text was scanned. */
  page: number
  boxes: PiiBox[]
}

export interface PiiReport {
  /** "boxes" when findings are placed on pages, "text" when only the text was scanned. */
  mode: 'boxes' | 'text'
  findings: PiiFinding[]
  /** True when the server can burn regions into a new version. */
  redactable: boolean
}

export interface RedactRegion extends PiiBox {
  page: number
}

export const pii = {
  get: (docId: ID) => http.get<PiiReport>(`/documents/${enc(docId)}/pii`),
  redact: (docId: ID, regions: RedactRegion[]) => http.post<unknown>(`/documents/${enc(docId)}/redact`, { confirm: true, regions }),
}

// ---- starter packs (taxonomy presets)

export interface StarterPack {
  id: string
  name: string
  description: string
  country: string
}

export interface StarterPackItem {
  name: string
  /** Already in the archive; applying leaves it alone. */
  exists: boolean
}

export interface StarterPackPreview extends StarterPack {
  folders: StarterPackItem[]
  kinds: StarterPackItem[]
  fields: StarterPackItem[]
  tags: StarterPackItem[]
  new: number
  existing: number
}

export interface StarterPackResult {
  results: Record<string, { created: number; updated: number; skipped: number; warnings?: string[] }>
}

export const starterPacks = {
  list: () => http.get<{ items: StarterPack[]; applied: string[] }>('/starter-packs'),
  preview: (id: string) => http.get<StarterPackPreview>(`/starter-packs/${enc(id)}/preview`),
  apply: (id: string) => http.post<StarterPackResult>(`/starter-packs/${enc(id)}/apply`),
}

export interface StarterSetItem {
  name: string
  exists: boolean
}

/** What applying the home starter set added. Existing names are left alone. */
export interface StarterSetReport {
  id: string
  name: string
  description: string
  kinds: StarterSetItem[]
  tags: StarterSetItem[]
  kindsAdded: number
  tagsAdded: number
  present: number
  added: number
}

export const starterSet = {
  preview: () => http.get<StarterSetReport>('/starter-set'),
  apply: () => http.post<StarterSetReport>('/starter-set'),
}

// ---- OCR engine routing

export type OcrEngineId = 'ocrmypdf' | 'vision' | 'remote'

export interface OcrEngines {
  /** Engines in the order they are tried. */
  engines: OcrEngineId[]
  minConfidence: number
  remoteUrl: string
  visionMaxPages: number
  remoteTokenSet: boolean
  available: Record<OcrEngineId, { ok: boolean; reason?: string }>
}

export interface OcrEnginesUpdate {
  engines: OcrEngineId[]
  minConfidence: number
  remoteUrl: string
  visionMaxPages: number
  /** Omit to keep the stored token; an empty string removes it. */
  remoteToken?: string
}

export const ocrEngines = {
  get: () => http.get<OcrEngines>('/ocr/engines'),
  save: (body: OcrEnginesUpdate) => http.put<OcrEngines>('/ocr/engines', body),
}

// ---- voice memo transcription

export interface VoiceSettings {
  baseUrl: string
  model: string
  language: string
  hasKey: boolean
  configured: boolean
  /** Set when memos would not be sent even though an endpoint is configured. */
  blocked?: string
}

export interface VoiceSettingsUpdate {
  baseUrl: string
  model: string
  language: string
  /** Omit to keep the stored key; an empty string removes it. */
  apiKey?: string
}

export const voiceSettings = {
  get: () => http.get<VoiceSettings>('/voice/settings'),
  save: (body: VoiceSettingsUpdate) => http.put<VoiceSettings>('/voice/settings', body),
}
