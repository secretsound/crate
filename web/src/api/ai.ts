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

export interface AIConfig {
  enabled: boolean
  localOnly: boolean
  provider: '' | 'ollama' | 'openai' | 'anthropic'
  neighborK: number
  ollama: { baseUrl: string; model: string; embedModel: string }
  openai: { baseUrl: string; model: string; embedModel: string }
  anthropic: { model: string }
  hasOpenaiKey: boolean
  hasAnthropicKey: boolean
  vectorBackend?: string
}

export interface AISettingsWrite extends AIConfig {
  openaiApiKey?: string
  anthropicApiKey?: string
}

export const ai = {
  settings: () => http.get<AIConfig>('/ai/settings'),
  saveSettings: (body: AISettingsWrite) => http.put<AIConfig>('/ai/settings', body),
  test: () => http.post<{ provider: string }>('/ai/test', {}),
  suggestions: (id: ID) => http.get<{ items: Suggestion[] }>(`/documents/${enc(id)}/suggestions`),
  requestSuggestions: (id: ID) => http.post<{ jobId: string }>(`/documents/${enc(id)}/suggestions`, {}),
  dismissSuggestions: (id: ID, fields: string[]) =>
    http.post<{ items: Suggestion[] }>(`/documents/${enc(id)}/suggestions`, { dismiss: fields }),
  applySuggestions: (id: ID, fields: string[]) =>
    http.post<ApplySuggestionsResult>(`/documents/${enc(id)}/suggestions/apply`, { fields }),
  chat: (body: { message: string; conversationId?: string }) => http.post<ChatReply>('/chat', body),
  conversation: (id: string) => http.get<ChatConversation>(`/chat/${enc(id)}`),
}
