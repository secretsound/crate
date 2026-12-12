import type {
  ActionResult,
  AppNotification,
  AutomationInput,
  AutomationRule,
  AutomationRun,
  AutomationTemplate,
  Destination,
  DestinationInput,
  DryRun,
  NotificationPreferences,
  ProviderSpec,
} from '../src/api/automations'
import { db, onResetDb } from './db'

type Handler = (req: Request, url: URL, params: string[]) => Response | Promise<Response>
type Thrower = (message: string) => Error

interface Errs {
  bad: Thrower
  notFound: (what?: string) => Error
  forbidden: Thrower
}

const PROVIDERS: ProviderSpec[] = [
  { id: 'crate', requiredConfig: [], requiredSecrets: [], secrets: [] },
  { id: 'smtp', requiredConfig: ['host', 'from', 'to'], requiredSecrets: [], secrets: ['password'] },
  { id: 'webhook', requiredConfig: ['url'], requiredSecrets: [], secrets: ['hmacSecret', 'authorization'] },
  { id: 'ntfy', requiredConfig: ['topic'], requiredSecrets: [], secrets: ['token'] },
  { id: 'gotify', requiredConfig: ['server'], requiredSecrets: ['token'], secrets: ['token'] },
  { id: 'pushover', requiredConfig: [], requiredSecrets: ['userKey', 'apiToken'], secrets: ['userKey', 'apiToken'] },
  { id: 'discord', requiredConfig: [], requiredSecrets: ['webhookUrl'], secrets: ['webhookUrl'] },
  { id: 'slack', requiredConfig: [], requiredSecrets: ['webhookUrl'], secrets: ['webhookUrl'] },
  { id: 'telegram', requiredConfig: ['chatId'], requiredSecrets: ['botToken'], secrets: ['botToken'] },
  { id: 'matrix', requiredConfig: ['homeserver', 'roomId'], requiredSecrets: ['accessToken'], secrets: ['accessToken'] },
  { id: 'teams', requiredConfig: [], requiredSecrets: ['webhookUrl'], secrets: ['webhookUrl'] },
  { id: 'homeassistant', requiredConfig: ['url', 'service'], requiredSecrets: ['token'], secrets: ['token'] },
  { id: 'apprise', requiredConfig: ['url'], requiredSecrets: [], secrets: ['urls'] },
]

const TEMPLATES: AutomationTemplate[] = [
  {
    id: 'expiry-reminder',
    icon: 'calendar-clock',
    name: 'Remind me 30 days before anything expires',
    description: 'Get a heads-up a month before a passport, insurance or warranty runs out.',
    rule: {
      name: 'Expiry reminder',
      description: '',
      enabled: true,
      trigger: { type: 'date.reached', field: 'expiry_date', offset: '-30d' },
      conditions: { op: 'and', items: [] },
      actions: [{
        type: 'notify',
        params: {
          userIds: [],
          priority: 'high',
          title: '{{document.title}} expires in {{reminder.daysLeft}} days',
          message: 'It expires on {{reminder.date}}. Time to renew?',
        },
      }],
    },
  },
  {
    id: 'tag-bills',
    icon: 'receipt',
    name: 'Tag bills from a sender and notify me',
    description: 'When a document from a sender you choose arrives, tag it and send a notification.',
    rule: {
      name: 'Bills from a sender',
      description: '',
      enabled: true,
      trigger: { type: 'document.added' },
      conditions: { op: 'and', items: [{ field: 'correspondent', operator: 'is', value: [] }] },
      actions: [
        { type: 'addTags', params: { tagIds: [] } },
        { type: 'notify', params: { userIds: [], title: 'New bill from {{document.correspondent}}', message: '{{document.title}}' } },
      ],
    },
  },
  {
    id: 'family-inbox',
    icon: 'users',
    name: 'Notify family when a new document lands in Inbox',
    description: 'Everyone gets an in-app and push notification for new, unfiled documents.',
    rule: {
      name: 'New document in Inbox',
      description: '',
      enabled: true,
      trigger: { type: 'document.added' },
      conditions: { op: 'and', items: [{ field: 'folder', operator: 'isEmpty' }] },
      actions: [{
        type: 'notify',
        params: { allUsers: true, title: 'New in Inbox: {{document.title}}', message: 'Added from {{document.source}}.' },
      }],
    },
  },
  {
    id: 'failures-ntfy',
    icon: 'triangle-alert',
    name: 'Send processing failures to ntfy',
    description: "Push a message to your ntfy topic whenever a document can't be processed.",
    rule: {
      name: 'Processing failures',
      description: '',
      enabled: true,
      trigger: { type: 'processing.failed' },
      conditions: { op: 'and', items: [] },
      actions: [{
        type: 'notify',
        params: { destinationId: '', priority: 'high', title: "Couldn't process {{document.filename}}", message: '{{error}}' },
      }],
    },
  },
  {
    id: 'weekly-digest',
    icon: 'newspaper',
    name: 'Weekly digest of new documents',
    description: 'Every Monday morning, a list of everything added in the past week.',
    rule: {
      name: 'Weekly digest',
      description: '',
      enabled: true,
      trigger: { type: 'schedule', cron: '0 8 * * 1', mode: 'digest' },
      conditions: { op: 'and', items: [] },
      actions: [{ type: 'notify', params: { userIds: [], title: '{{count}} new documents this week', message: '{{documents}}' } }],
    },
  },
]

let seq = 0
let rules: AutomationRule[] = []
let destinations: Destination[] = []
const secrets = new Map<string, Record<string, string>>()
let notes: AppNotification[] = []
let runs = new Map<string, AutomationRun[]>()
let prefs: NotificationPreferences = blankPrefs()
const pushes: { endpoint: string }[] = []

function blankPrefs(): NotificationPreferences {
  return { push: true, email: false, quietHours: { enabled: false, start: '22:00', end: '07:00', timezone: '' }, pushDevices: 0 }
}

function seed() {
  seq = 0
  secrets.clear()
  runs = new Map()
  pushes.length = 0
  prefs = { ...blankPrefs(), quietHours: { enabled: true, start: '22:00', end: '07:00', timezone: 'America/Los_Angeles' } }
  destinations = [{
    id: 'dest_family',
    name: 'Family ntfy',
    provider: 'ntfy',
    config: { topic: 'crate-family', server: 'https://ntfy.sh' },
    secretFields: [],
    enabled: true,
    lastUsedAt: null,
    lastError: '',
  }]
  rules = [
    {
      id: 'auto_bills',
      name: 'Tag bills from Comcast',
      description: 'File utility bills and ping the family.',
      enabled: true,
      trigger: { type: 'document.added' },
      conditions: { op: 'and', items: [{ field: 'correspondent', operator: 'is', value: ['cor_comcast'] }] },
      actions: [
        { type: 'addTags', params: { tagIds: ['tag_to_pay'] } },
        { type: 'notify', params: { destinationId: 'dest_family', title: 'New bill: {{document.title}}', message: 'From {{document.correspondent}}' } },
      ],
      lastRunAt: null,
      lastRunStatus: '',
    },
    {
      id: 'auto_expiry',
      name: 'Expiry reminder',
      description: 'A month before a date field.',
      enabled: true,
      trigger: { type: 'date.reached', field: 'expiry_date', offset: '-30d' },
      conditions: { op: 'and', items: [] },
      actions: [{ type: 'notify', params: { allUsers: true, title: '{{document.title}} expires soon', message: '{{reminder.date}}' } }],
      lastRunAt: null,
      lastRunStatus: '',
    },
  ]
  notes = [{
    id: 'ntf_demo',
    title: 'New bill from Comcast',
    body: 'Internet bill for December is ready to file.',
    link: '/inbox',
    level: 'info',
    ruleId: 'auto_bills',
    documentId: null,
    readAt: null,
    createdAt: new Date().toISOString(),
  }]
}

onResetDb.push(seed)
seed()

function json(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'Content-Type': 'application/json; charset=utf-8' },
  })
}

function noContent(): Response {
  return new Response(null, { status: 204 })
}

async function readJson(req: Request, bad: Thrower): Promise<Record<string, unknown>> {
  const text = await req.text()
  if (!text) return {}
  try {
    const data: unknown = JSON.parse(text)
    if (data && typeof data === 'object' && !Array.isArray(data)) return data as Record<string, unknown>
  } catch {
    // fall through
  }
  throw bad('Request body must be a JSON object')
}

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

function admin(err: Errs) {
  if (db.session?.role !== 'admin') throw err.forbidden('Only an administrator can edit automations.')
}

function ruleById(id: string, err: Errs): AutomationRule {
  const rule = rules.find((r) => r.id === id)
  if (!rule) throw err.notFound('automation')
  return rule
}

function asInput(body: Record<string, unknown>, err: Errs, fallbackEnabled = true): AutomationInput {
  const name = typeof body.name === 'string' ? body.name.trim() : ''
  if (!name) throw err.bad('name is required')
  const actions = Array.isArray(body.actions) ? body.actions : []
  if (!actions.length) throw err.bad('at least one action is required')
  const trigger = body.trigger
  if (!trigger || typeof trigger !== 'object') throw err.bad('trigger is required')
  const conditions = body.conditions && typeof body.conditions === 'object'
    ? body.conditions as AutomationInput['conditions']
    : { op: 'and' as const, items: [] }
  return {
    name,
    description: typeof body.description === 'string' ? body.description : '',
    enabled: typeof body.enabled === 'boolean' ? body.enabled : fallbackEnabled,
    trigger: trigger as AutomationInput['trigger'],
    conditions,
    actions: actions as AutomationInput['actions'],
  }
}

function view(rule: AutomationRule): AutomationRule {
  const out = clone(rule)
  if (out.trigger.type === 'schedule' && out.trigger.cron) out.nextRunAt = null
  return out
}

function actionResults(rule: AutomationInput): ActionResult[] {
  return rule.actions.map((action) => ({
    type: action.type,
    summary: action.type,
    changed: false,
  }))
}

function dryRun(rule: AutomationInput, documentId: string | undefined, err: Errs): DryRun {
  if (documentId) {
    const doc = db.docs.find((d) => d.id === documentId && !d.deletedAt)
    if (!doc) throw err.notFound('document')
    return { matched: true, conditions: [], actions: actionResults(rule), status: 'success', documents: [{ id: doc.id, title: doc.title }] }
  }
  return { matched: true, conditions: [], actions: actionResults(rule), status: 'success' }
}

function recordRun(rule: AutomationRule, status: string): AutomationRun {
  const run: AutomationRun = {
    id: `run_${++seq}`,
    ruleId: rule.id,
    trigger: 'manual',
    status,
    error: '',
    actions: actionResults(rule),
    durationMs: 4,
    depth: 0,
    createdAt: new Date().toISOString(),
  }
  const list = runs.get(rule.id) ?? []
  list.unshift(run)
  runs.set(rule.id, list)
  rule.lastRunAt = run.createdAt
  rule.lastRunStatus = status
  return run
}

/** Registers automation and notification routes on the mock router. */
export function registerAutomationRoutes(route: (method: string, path: string, handler: Handler) => void, err: Errs) {
  route('GET', '/notifications', (_req, url) => {
    const unread = url.searchParams.get('unread') === 'true'
    const items = notes.filter((n) => !unread || !n.readAt)
    return json({ items, unreadCount: notes.filter((n) => !n.readAt).length })
  })
  route('PATCH', '/notifications', async (req) => {
    const body = await readJson(req, err.bad)
    const all = body.all === true
    const ids = Array.isArray(body.ids) ? body.ids.map(String) : []
    const read = body.read !== false
    const when = new Date().toISOString()
    for (const note of notes) {
      if (all || ids.includes(note.id)) note.readAt = read ? when : null
    }
    return noContent()
  })
  route('POST', '/notifications/test', () => {
    notes.unshift({
      id: `ntf_${++seq}`,
      title: 'Test notification',
      body: 'This is a test from Crate.',
      link: '/automations/destinations#preferences',
      level: 'info',
      readAt: null,
      createdAt: new Date().toISOString(),
    })
    return json({ ok: true })
  })
  route('GET', '/me/notification-preferences', () => json({ ...prefs, pushDevices: pushes.length }))
  route('PUT', '/me/notification-preferences', async (req) => {
    const body = await readJson(req, err.bad)
    const hours = body.quietHours
    if (!hours || typeof hours !== 'object') throw err.bad('quietHours is required')
    const q = hours as Record<string, unknown>
    const start = String(q.start ?? '')
    const end = String(q.end ?? '')
    if (!/^\d{2}:\d{2}$/.test(start) || !/^\d{2}:\d{2}$/.test(end)) throw err.bad('quiet hours must be HH:MM')
    prefs = {
      push: body.push !== false,
      email: body.email === true,
      quietHours: { enabled: q.enabled === true, start, end, timezone: String(q.timezone ?? '') },
      pushDevices: pushes.length,
    }
    return json(prefs)
  })
  route('GET', '/push/vapid-public-key', () => json({ publicKey: 'BMockVapidPublicKeyForLocalDevelopmentOnlyXXXXXXXX' }))
  route('POST', '/push/subscriptions', async (req) => {
    const body = await readJson(req, err.bad)
    const endpoint = typeof body.endpoint === 'string' ? body.endpoint : ''
    if (!endpoint.startsWith('https://')) throw err.bad('endpoint must be https')
    if (!pushes.some((p) => p.endpoint === endpoint)) pushes.push({ endpoint })
    return json({ ok: true }, 201)
  })
  route('DELETE', '/push/subscriptions', async (req, url) => {
    let endpoint = url.searchParams.get('endpoint') ?? ''
    if (!endpoint) {
      const body = await readJson(req, err.bad)
      endpoint = typeof body.endpoint === 'string' ? body.endpoint : ''
    }
    const i = pushes.findIndex((p) => p.endpoint === endpoint)
    if (i >= 0) pushes.splice(i, 1)
    return noContent()
  })

  route('GET', '/automations/meta', () => {
    admin(err)
    return json({
      triggers: [
        'document.added', 'document.processed', 'document.updated', 'document.tagged', 'document.moved',
        'field.changed', 'date.reached', 'schedule', 'processing.failed', 'backup.failed', 'storage.low', 'integrity.failed', 'gap.detected', 'retention.due',
      ],
      sources: ['upload', 'email', 'consume', 'cloud', 'webdav', 'api'],
      actions: ['addTags', 'removeTags', 'setFolder', 'setCorrespondent', 'setDocumentType', 'setTitle', 'addNote', 'notify', 'webhook'].map((type) => ({
        type,
        needsDocument: type !== 'notify',
        builtIn: true,
      })),
      fields: [{ key: 'expiry_date', name: 'Expiry date', type: 'date' }],
    })
  })
  route('GET', '/automations/templates', () => {
    admin(err)
    return json({ items: TEMPLATES })
  })
  route('POST', '/automations/test', async (req) => {
    admin(err)
    const body = await readJson(req, err.bad)
    const rule = body.rule
    if (!rule || typeof rule !== 'object') throw err.bad('rule is required')
    const input = asInput(rule as Record<string, unknown>, err)
    const documentId = typeof body.documentId === 'string' ? body.documentId : undefined
    return json(dryRun(input, documentId, err))
  })
  route('GET', '/automations', () => {
    admin(err)
    return json({ items: rules.map(view) })
  })
  route('POST', '/automations', async (req) => {
    admin(err)
    const input = asInput(await readJson(req, err.bad), err)
    const rule: AutomationRule = { ...input, id: `auto_${++seq}`, lastRunAt: null, lastRunStatus: '' }
    rules.unshift(rule)
    return json(view(rule), 201)
  })
  route('GET', '/automations/:id', (_req, _url, params) => {
    admin(err)
    return json(view(ruleById(params[0] ?? '', err)))
  })
  route('PUT', '/automations/:id', async (req, _url, params) => {
    admin(err)
    const rule = ruleById(params[0] ?? '', err)
    const input = asInput(await readJson(req, err.bad), err)
    Object.assign(rule, input)
    return json(view(rule))
  })
  route('PATCH', '/automations/:id', async (req, _url, params) => {
    admin(err)
    const rule = ruleById(params[0] ?? '', err)
    const body = await readJson(req, err.bad)
    if (typeof body.enabled === 'boolean') rule.enabled = body.enabled
    if (typeof body.name === 'string' && body.name.trim()) rule.name = body.name.trim()
    return json(view(rule))
  })
  route('DELETE', '/automations/:id', (_req, _url, params) => {
    admin(err)
    const id = params[0] ?? ''
    const i = rules.findIndex((r) => r.id === id)
    if (i < 0) throw err.notFound('automation')
    rules.splice(i, 1)
    runs.delete(id)
    return noContent()
  })
  route('POST', '/automations/:id/test', async (req, _url, params) => {
    admin(err)
    const rule = ruleById(params[0] ?? '', err)
    const body = await readJson(req, err.bad)
    const documentId = typeof body.documentId === 'string' ? body.documentId : undefined
    return json(dryRun(rule, documentId, err))
  })
  route('GET', '/automations/:id/runs', (_req, _url, params) => {
    admin(err)
    ruleById(params[0] ?? '', err)
    return json({ items: runs.get(params[0] ?? '') ?? [] })
  })
  route('POST', '/automations/:id/run', (_req, _url, params) => {
    admin(err)
    const rule = ruleById(params[0] ?? '', err)
    recordRun(rule, 'success')
    return json({ queued: true }, 202)
  })

  route('GET', '/notification-destinations/providers', () => {
    admin(err)
    return json({ items: PROVIDERS })
  })
  route('POST', '/notification-destinations/test', async (req) => {
    admin(err)
    const body = await readJson(req, err.bad)
    const name = typeof body.name === 'string' ? body.name.trim() : ''
    if (!name) throw err.bad('name is required')
    return json({ ok: true })
  })
  route('GET', '/notification-destinations', () => {
    admin(err)
    return json({ items: destinations.map((d) => clone(d)) })
  })
  route('POST', '/notification-destinations', async (req) => {
    admin(err)
    const body = (await readJson(req, err.bad)) as DestinationInput
    const name = body.name?.trim() ?? ''
    const provider = body.provider ?? ''
    if (!name || !PROVIDERS.some((p) => p.id === provider)) throw err.bad('name and provider are required')
    const spec = PROVIDERS.find((p) => p.id === provider)!
    const dest: Destination = {
      id: `dest_${++seq}`,
      name,
      provider,
      config: { ...(body.config ?? {}) },
      secretFields: Object.keys(body.secrets ?? {}).filter((k) => spec.secrets.includes(k) && body.secrets?.[k]),
      enabled: body.enabled !== false,
      lastUsedAt: null,
      lastError: '',
    }
    if (body.secrets) secrets.set(dest.id, Object.fromEntries(Object.entries(body.secrets).filter((e): e is [string, string] => typeof e[1] === 'string' && !!e[1])))
    destinations.unshift(dest)
    return json(clone(dest), 201)
  })
  route('GET', '/notification-destinations/:id', (_req, _url, params) => {
    admin(err)
    const dest = destinations.find((d) => d.id === params[0])
    if (!dest) throw err.notFound('destination')
    return json(clone(dest))
  })
  route('PATCH', '/notification-destinations/:id', async (req, _url, params) => {
    admin(err)
    const dest = destinations.find((d) => d.id === params[0])
    if (!dest) throw err.notFound('destination')
    const body = (await readJson(req, err.bad)) as DestinationInput
    if (typeof body.name === 'string' && body.name.trim()) dest.name = body.name.trim()
    if (body.config) dest.config = { ...dest.config, ...body.config }
    if (typeof body.enabled === 'boolean') dest.enabled = body.enabled
    if (body.secrets) {
      const saved = secrets.get(dest.id) ?? {}
      for (const [k, v] of Object.entries(body.secrets)) {
        if (v) saved[k] = v
        else delete saved[k]
      }
      secrets.set(dest.id, saved)
      dest.secretFields = Object.keys(saved)
    }
    return json(clone(dest))
  })
  route('DELETE', '/notification-destinations/:id', (_req, _url, params) => {
    admin(err)
    const i = destinations.findIndex((d) => d.id === params[0])
    if (i < 0) throw err.notFound('destination')
    destinations.splice(i, 1)
    secrets.delete(params[0] ?? '')
    return noContent()
  })
  route('POST', '/notification-destinations/:id/test', (_req, _url, params) => {
    admin(err)
    const dest = destinations.find((d) => d.id === params[0])
    if (!dest) throw err.notFound('destination')
    dest.lastUsedAt = new Date().toISOString()
    dest.lastError = ''
    return json({ ok: true })
  })
}
