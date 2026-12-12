import { http } from './client'
import type { ID, Items } from './types'

export interface Trigger {
  type: string
  sources?: string[]
  tagIds?: string[]
  folderId?: string
  includeSubfolders?: boolean
  field?: string
  offset?: string
  cron?: string
  mode?: string
}

export interface ConditionNode {
  op?: 'and' | 'or' | ''
  items?: ConditionNode[]
  field?: string
  operator?: string
  value?: unknown
  key?: string
}

export interface AutomationAction {
  id?: string
  type: string
  params?: Record<string, unknown>
}

/** A rule as stored, plus nextRunAt on schedule rules. */
export interface AutomationRule {
  id: ID
  name: string
  description: string
  enabled: boolean
  trigger: Trigger
  conditions: ConditionNode
  actions: AutomationAction[]
  createdAt?: string
  updatedAt?: string
  lastRunAt?: string | null
  lastRunStatus?: string
  nextRunAt?: string | null
}

/** Body for create and replace. */
export type AutomationInput = Omit<AutomationRule, 'id' | 'createdAt' | 'updatedAt' | 'lastRunAt' | 'lastRunStatus' | 'nextRunAt'>

export interface AutomationTemplate {
  id: string
  name: string
  description: string
  icon: string
  rule: AutomationInput
}

export interface ActionInfo {
  type: string
  needsDocument: boolean
  builtIn: boolean
}

export interface FieldInfo {
  key: string
  name: string
  type: string
}

export interface AutomationMeta {
  triggers: string[]
  sources: string[]
  actions: ActionInfo[]
  fields: FieldInfo[]
}

export interface ActionResult {
  actionId?: string
  type: string
  summary: string
  changed: boolean
  skipped?: boolean
  error?: string
}

export interface DryRun {
  matched: boolean
  conditions: { field?: string; operator?: string; matched: boolean; error?: string }[]
  actions: ActionResult[]
  status: string
  error?: string
  documents?: { id: string; title: string }[]
}

export interface AutomationRun {
  id: ID
  ruleId: ID
  documentId?: string | null
  documentTitle?: string
  trigger: string
  status: string
  error: string
  actions: ActionResult[]
  durationMs: number
  depth: number
  createdAt: string
}

export interface Destination {
  id: ID
  name: string
  provider: string
  config: Record<string, unknown>
  secretFields: string[]
  enabled: boolean
  lastUsedAt?: string | null
  lastError?: string
}

export interface DestinationInput {
  name?: string
  provider?: string
  config?: Record<string, unknown>
  secrets?: Record<string, string | null>
  enabled?: boolean
}

export interface ProviderSpec {
  id: string
  requiredConfig: string[]
  requiredSecrets: string[]
  secrets: string[]
}

export interface AppNotification {
  id: ID
  title: string
  body: string
  link: string
  level: string
  ruleId?: string | null
  documentId?: string | null
  readAt?: string | null
  createdAt: string
}

export interface NotificationList {
  items: AppNotification[]
  unreadCount: number
}

export interface QuietHours {
  enabled: boolean
  start: string
  end: string
  timezone: string
}

export interface NotificationPreferences {
  push: boolean
  email: boolean
  quietHours: QuietHours
  pushDevices: number
}

export interface TestResult {
  ok: boolean
  error?: string
}

const enc = encodeURIComponent

export function blankRule(): AutomationInput {
  return {
    name: '',
    description: '',
    enabled: true,
    trigger: { type: 'document.added' },
    conditions: { op: 'and', items: [] },
    actions: [{ type: 'addTags', params: { tagIds: [] } }],
  }
}

export const automations = {
  list: () => http.get<Items<AutomationRule>>('/automations'),
  get: (id: ID) => http.get<AutomationRule>(`/automations/${enc(id)}`),
  create: (rule: AutomationInput) => http.post<AutomationRule>('/automations', rule),
  update: (id: ID, rule: AutomationInput) => http.put<AutomationRule>(`/automations/${enc(id)}`, rule),
  patch: (id: ID, body: Partial<AutomationInput>) => http.patch<AutomationRule>(`/automations/${enc(id)}`, body),
  remove: (id: ID) => http.delete(`/automations/${enc(id)}`),
  test: (id: ID, documentId?: string) =>
    http.post<DryRun>(`/automations/${enc(id)}/test`, documentId ? { documentId } : {}),
  testDraft: (rule: AutomationInput, documentId?: string) =>
    http.post<DryRun>('/automations/test', { rule, documentId: documentId || undefined }),
  runs: (id: ID) => http.get<Items<AutomationRun>>(`/automations/${enc(id)}/runs`),
  run: (id: ID) => http.post<{ queued: boolean }>(`/automations/${enc(id)}/run`),
  templates: () => http.get<Items<AutomationTemplate>>('/automations/templates'),
  meta: () => http.get<AutomationMeta>('/automations/meta'),
}

export const destinations = {
  list: () => http.get<Items<Destination>>('/notification-destinations'),
  providers: () => http.get<Items<ProviderSpec>>('/notification-destinations/providers'),
  create: (body: DestinationInput) => http.post<Destination>('/notification-destinations', body),
  update: (id: ID, body: DestinationInput) => http.patch<Destination>(`/notification-destinations/${enc(id)}`, body),
  remove: (id: ID) => http.delete(`/notification-destinations/${enc(id)}`),
  test: (id: ID) => http.post<TestResult>(`/notification-destinations/${enc(id)}/test`),
}

export const notifications = {
  list: (unread = false) =>
    http.get<NotificationList>('/notifications', { query: unread ? { unread: true } : undefined }),
  markRead: (body: { ids?: ID[]; all?: boolean; read?: boolean }) => http.patch<void>('/notifications', body),
  test: () => http.post<TestResult>('/notifications/test'),
  preferences: () => http.get<NotificationPreferences>('/me/notification-preferences'),
  savePreferences: (body: Omit<NotificationPreferences, 'pushDevices'>) =>
    http.put<NotificationPreferences>('/me/notification-preferences', body),
  vapidKey: () => http.get<{ publicKey: string }>('/push/vapid-public-key'),
  subscribe: (body: { endpoint: string; keys: { p256dh: string; auth: string } }) =>
    http.post<void>('/push/subscriptions', body),
  unsubscribe: (endpoint: string) => http.delete('/push/subscriptions', { query: { endpoint } }),
}
