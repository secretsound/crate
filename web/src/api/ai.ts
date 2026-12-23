import { http } from './client'
import type { Document, ID } from './types'

const enc = encodeURIComponent

export interface Suggestion {
  id: string
  documentId: ID
  field: string
  value: unknown
  label: string
  confidence?: number
  status: string
  /** `embedding` (matched by similarity), `llm` (language model) or empty for metadata. */
  source?: 'embedding' | 'llm' | string
  /** tag | entity | sender | kind | folder for matching suggestions. */
  target?: string
  /** Proposes an option that does not exist yet; accepting creates it. */
  isNew?: boolean
  auto?: boolean
}

export interface ApplySuggestionsResult {
  applied: string[]
  errors?: Record<string, string>
  document?: Document
}

export interface Citation {
  documentId: ID
  page: number | null
  snippet: string
  title: string
}

export interface ChatReply {
  conversationId: string
  answer: string
  citations: Citation[]
}

export interface ChatMessage {
  id: string
  role: string
  content: string
  citations?: Citation[]
  createdAt: string
}

export interface ChatConversation {
  id: string
  title: string
  messages: ChatMessage[]
}

export type AIProvider = '' | 'ollama' | 'openai' | 'anthropic'

/** One model's provider settings. The API key is write-only. */
export interface AIRole {
  provider: AIProvider
  baseUrl: string
  model: string
  hasKey?: boolean
  apiKey?: string
  /** When on, calls that use this model wait so only one runs at a time. */
  oneAtATime: boolean
}

export interface AIMatchTargets {
  tags: boolean
  entities: boolean
  senders: boolean
  kinds: boolean
  folders: boolean
}

export interface AIMatching {
  autoApplyThreshold: number
  suggestThreshold: number
  targets: AIMatchTargets
  allowCreateNew: boolean
  useLanguageModel: boolean
  maxCandidates: number
}

export interface AIConfig {
  enabled: boolean
  /** Matching model: embeddings for search, similarity and automatic matching. */
  embedding: AIRole
  /** Assistant model: Ask, metadata extraction and the matching fallback. */
  language: AIRole
  matching: AIMatching
  neighborK: number
  vectorBackend?: string
}

export type AIRoleName = 'embedding' | 'language'

export interface AITestResult {
  role: AIRoleName
  provider: string
  model: string
  dims?: number
  millis: number
}

export interface AIActivity {
  days: number
  autoApplied: number
  suggested: number
  new: number
  accepted: number
  dismissed: number
}

export interface MatchItem {
  target: string
  optionId?: string
  name: string
  score: number
  nameScore?: number
  voteScore?: number
  source: 'embedding' | 'llm'
  action: 'applied' | 'suggested' | 'new' | 'below'
}

export interface MatchReport {
  documentId: string
  title: string
  items: MatchItem[]
  skipped?: string
  notes?: string[]
  autoApplyThreshold: number
  suggestThreshold: number
  dryRun: boolean
}

export type RerunScope = 'all' | 'unlabeled'

export const ai = {
  settings: () => http.get<AIConfig>('/ai/settings'),
  saveSettings: (body: Partial<AIConfig>) => http.put<AIConfig>('/ai/settings', body),
  /** Tests one role, optionally with unsaved values (an empty key uses the stored one). */
  test: (role: AIRoleName, config?: Partial<AIRole>) =>
    http.post<{ results: AITestResult[]; provider: string }>('/ai/test', { role, config }),
  activity: (days = 7) => http.get<AIActivity>('/ai/activity', { query: { days } }),
  rerunMatching: (scope: RerunScope) => http.post<{ queued: number; scope: RerunScope }>('/ai/match/rerun', { scope }),
  previewMatching: (documentId: ID) => http.post<MatchReport>('/ai/match/preview', { documentId }),
  suggestions: (id: ID) => http.get<{ items: Suggestion[] }>(`/documents/${enc(id)}/suggestions`),
  requestSuggestions: (id: ID) => http.post<{ jobId: string }>(`/documents/${enc(id)}/suggestions`, {}),
  dismissSuggestions: (id: ID, fields: string[]) =>
    http.post<{ items: Suggestion[] }>(`/documents/${enc(id)}/suggestions`, { dismiss: fields }),
  applySuggestions: (id: ID, fields: string[]) =>
    http.post<ApplySuggestionsResult>(`/documents/${enc(id)}/suggestions/apply`, { fields }),
  chat: (body: { message: string; conversationId?: string }) => http.post<ChatReply>('/chat', body),
  conversation: (id: string) => http.get<ChatConversation>(`/chat/${enc(id)}`),
}
