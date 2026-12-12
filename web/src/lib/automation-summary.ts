import type { AutomationAction, AutomationInput, ConditionNode } from '@/api/automations'

/** Resolves ids to the names a person would recognize. */
export interface SummaryNames {
  tag?: (id: string) => string
  folder?: (id: string) => string
  correspondent?: (id: string) => string
  documentType?: (id: string) => string
  user?: (id: string) => string
  destination?: (id: string) => string
  field?: (key: string) => string
}

export type SummaryT = (key: string, values?: Record<string, string | number>) => string

const WEEKDAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']

function call(t: SummaryT, key: string, values?: Record<string, string | number>): string {
  return values ? t(key, values) : t(key)
}

function joinList(parts: string[], conj: string): string {
  const clean = parts.filter(Boolean)
  if (clean.length <= 1) return clean[0] ?? ''
  if (clean.length === 2) return `${clean[0]} ${conj} ${clean[1]}`
  return `${clean.slice(0, -1).join(', ')} ${conj} ${clean[clean.length - 1]}`
}

function strings(value: unknown): string[] {
  if (Array.isArray(value)) return value.map((v) => String(v)).filter(Boolean)
  if (typeof value === 'string' && value.trim()) return [value.trim()]
  if (typeof value === 'number') return [String(value)]
  return []
}

function text(value: unknown): string {
  return strings(value)[0] ?? ''
}

function params(action: AutomationAction): Record<string, unknown> {
  return action.params ?? {}
}

function named(ids: string[], lookup?: (id: string) => string): string {
  return ids.map((id) => lookup?.(id) || id).join(', ')
}

function offsetAmount(offset: string, t: SummaryT): string {
  const m = offset.trim().match(/^([+-]?)(\d+)([dwmy])?$/)
  if (!m) return offset
  const n = Number(m[2])
  const unit = m[3] || 'd'
  const key =
    unit === 'w'
      ? n === 1
        ? 'automations.summary.week'
        : 'automations.summary.weeks'
      : unit === 'm'
        ? n === 1
          ? 'automations.summary.month'
          : 'automations.summary.months'
        : unit === 'y'
          ? n === 1
            ? 'automations.summary.year'
            : 'automations.summary.years'
          : n === 1
            ? 'automations.summary.day'
            : 'automations.summary.days'
  return `${n} ${call(t, key)}`
}

function scheduleWhen(cron: string, t: SummaryT): string {
  const expr = cron.trim()
  if (expr === '@daily') return call(t, 'automations.summary.everyDay')
  if (expr === '@weekly') return call(t, 'automations.summary.everyWeek')
  const m = expr.match(/^(\d{1,2}) (\d{1,2}) \* \* (\*|\d)$/)
  if (!m) return call(t, 'automations.summary.schedule', { cron: expr })
  const time = `${m[2]!.padStart(2, '0')}:${m[1]!.padStart(2, '0')}`
  if (m[3] === '*') return call(t, 'automations.summary.daily', { time })
  const day = WEEKDAYS[Number(m[3])]
  if (!day) return call(t, 'automations.summary.schedule', { cron: expr })
  return call(t, 'automations.summary.weekly', { day: call(t, `automations.summary.weekday.${day.toLowerCase()}`), time })
}

function whenPhrase(rule: AutomationInput, names: SummaryNames, t: SummaryT): string {
  const tr = rule.trigger
  switch (tr.type) {
    case 'document.added': {
      if (tr.sources?.length === 1) return call(t, 'automations.summary.addedVia', { source: tr.sources[0]! })
      if (tr.sources && tr.sources.length > 1)
        return call(t, 'automations.summary.addedVia', { source: tr.sources.join(', ') })
      return call(t, 'automations.summary.added')
    }
    case 'document.processed':
      return call(t, 'automations.summary.processed')
    case 'document.updated':
      return call(t, 'automations.summary.updated')
    case 'document.tagged':
      return tr.tagIds?.length
        ? call(t, 'automations.summary.taggedWith', { tags: named(tr.tagIds, names.tag) })
        : call(t, 'automations.summary.tagged')
    case 'document.moved':
      if (tr.folderId) {
        const folder = names.folder?.(tr.folderId) || tr.folderId
        return call(t, tr.includeSubfolders ? 'automations.summary.movedIntoTree' : 'automations.summary.movedTo', { folder })
      }
      return call(t, 'automations.summary.moved')
    case 'field.changed':
      return tr.field
        ? call(t, 'automations.summary.fieldChanged', { field: names.field?.(tr.field) || tr.field })
        : call(t, 'automations.summary.fieldChangedAny')
    case 'date.reached': {
      const field = names.field?.(tr.field || 'documentDate') || tr.field || call(t, 'automations.summary.documentDate')
      const off = (tr.offset ?? '').trim()
      if (!off || off === '0' || off === '0d' || off === '+0d') return call(t, 'automations.summary.onDate', { field })
      const amount = offsetAmount(off.replace(/^[+-]/, ''), t)
      const before = !off.startsWith('+')
      return call(t, before ? 'automations.summary.beforeDate' : 'automations.summary.afterDate', { when: amount, field })
    }
    case 'schedule': {
      const base = scheduleWhen(tr.cron || '', t)
      if (tr.mode === 'digest') return call(t, 'automations.summary.withDigest', { when: base })
      if (tr.mode === 'each') return call(t, 'automations.summary.forEach', { when: base })
      return base
    }
    case 'processing.failed':
      return call(t, 'automations.summary.failed')
    case 'backup.failed':
      return call(t, 'automations.summary.backup')
    case 'storage.low':
      return call(t, 'automations.summary.storage')
    case 'integrity.failed':
      return call(t, 'automations.summary.integrity')
    case 'gap.detected':
      return call(t, 'automations.summary.gap')
    case 'retention.due':
      return call(t, 'automations.summary.retention')
    default:
      return call(t, 'automations.summary.updated')
  }
}

function leaves(node: ConditionNode | undefined): { op: 'and' | 'or'; items: ConditionNode[] } {
  if (!node) return { op: 'and', items: [] }
  if (node.op === 'and' || node.op === 'or' || (node.items && !node.field)) {
    return { op: node.op === 'or' ? 'or' : 'and', items: (node.items ?? []).filter((it) => !isEmpty(it)) }
  }
  if (node.field) return { op: 'and', items: [node] }
  return { op: 'and', items: [] }
}

function isEmpty(node: ConditionNode): boolean {
  if (node.field) return false
  return !(node.items ?? []).some((it) => !isEmpty(it))
}

function conditionPhrase(node: ConditionNode, names: SummaryNames, t: SummaryT): string {
  if (node.op === 'and' || node.op === 'or' || (node.items && !node.field)) {
    const conj = call(t, node.op === 'or' ? 'automations.summary.or' : 'automations.summary.and')
    return joinList(
      (node.items ?? []).filter((it) => !isEmpty(it)).map((it) => conditionPhrase(it, names, t)),
      conj,
    )
  }
  const value = text(node.value)
  const list = named(strings(node.value), undefined)
  switch (node.field) {
    case 'source':
      return call(t, 'automations.summary.cond.source', { value: strings(node.value).join(', ') })
    case 'folder':
      if (node.operator === 'isEmpty') return call(t, 'automations.summary.cond.unfiled')
      if (node.operator === 'isSet') return call(t, 'automations.summary.cond.filed')
      if (node.operator === 'within' || node.operator === 'notWithin') {
        return call(t, node.operator === 'within' ? 'automations.summary.cond.folderWithin' : 'automations.summary.cond.folderOutside', {
          value: names.folder?.(value) || value,
        })
      }
      return call(t, node.operator === 'isNot' ? 'automations.summary.cond.folderNot' : 'automations.summary.cond.folder', {
        value: names.folder?.(value) || value,
      })
    case 'tags': {
      const tags = named(strings(node.value), names.tag)
      if (node.operator === 'isEmpty') return call(t, 'automations.summary.cond.noTags')
      if (node.operator === 'isSet') return call(t, 'automations.summary.cond.hasTags')
      if (node.operator === 'all') return call(t, 'automations.summary.cond.tagsAll', { value: tags })
      if (node.operator === 'none') return call(t, 'automations.summary.cond.tagsNone', { value: tags })
      return call(t, 'automations.summary.cond.tagsAny', { value: tags })
    }
    case 'correspondent': {
      const who = named(strings(node.value), names.correspondent)
      if (node.operator === 'isEmpty') return call(t, 'automations.summary.cond.noSender')
      if (node.operator === 'isSet') return call(t, 'automations.summary.cond.hasSender')
      return call(t, node.operator === 'isNot' ? 'automations.summary.cond.senderNot' : 'automations.summary.cond.sender', { value: who })
    }
    case 'documentType': {
      const kind = named(strings(node.value), names.documentType)
      if (node.operator === 'isEmpty') return call(t, 'automations.summary.cond.noKind')
      if (node.operator === 'isSet') return call(t, 'automations.summary.cond.hasKind')
      return call(t, node.operator === 'isNot' ? 'automations.summary.cond.kindNot' : 'automations.summary.cond.kind', { value: kind })
    }
    case 'filename':
    case 'title':
    case 'content':
      return call(t, `automations.summary.cond.${node.field}`, {
        op: call(t, `automations.summary.op.${node.operator || 'contains'}`),
        value,
      })
    case 'mimeType':
      return call(t, 'automations.summary.cond.mime', { value: strings(node.value).join(', ') || value })
    case 'size':
      return call(t, node.operator === 'lt' ? 'automations.summary.cond.sizeLt' : 'automations.summary.cond.sizeGt', { value })
    case 'customField':
      return call(t, 'automations.summary.cond.field', {
        field: names.field?.(node.key || '') || node.key || '',
        op: call(t, `automations.summary.op.${node.operator || 'equals'}`),
        value: list || value,
      })
    case 'documentDate':
      return call(t, 'automations.summary.cond.field', {
        field: call(t, 'automations.summary.documentDate'),
        op: call(t, `automations.summary.op.${node.operator || 'before'}`),
        value,
      })
    default:
      return node.field || ''
  }
}

function actionPhrase(action: AutomationAction, names: SummaryNames, t: SummaryT): string {
  const p = params(action)
  switch (action.type) {
    case 'addTags':
      return call(t, 'automations.summary.act.tag', { tags: named(strings(p.tagIds), names.tag) || call(t, 'automations.summary.aTag') })
    case 'removeTags':
      return call(t, 'automations.summary.act.untag', { tags: named(strings(p.tagIds), names.tag) })
    case 'setFolder': {
      const id = typeof p.folderId === 'string' ? p.folderId : ''
      return id
        ? call(t, 'automations.summary.act.move', { folder: names.folder?.(id) || id })
        : call(t, 'automations.summary.act.unfile')
    }
    case 'setCorrespondent': {
      const id = typeof p.correspondentId === 'string' ? p.correspondentId : ''
      return id
        ? call(t, 'automations.summary.act.sender', { name: names.correspondent?.(id) || id })
        : call(t, 'automations.summary.act.clearSender')
    }
    case 'setDocumentType': {
      const id = typeof p.documentTypeId === 'string' ? p.documentTypeId : ''
      return id
        ? call(t, 'automations.summary.act.kind', { name: names.documentType?.(id) || id })
        : call(t, 'automations.summary.act.clearKind')
    }
    case 'setTitle':
      return call(t, 'automations.summary.act.title')
    case 'addNote':
      return call(t, 'automations.summary.act.note')
    case 'notify': {
      if (typeof p.destinationId === 'string' && p.destinationId) {
        return call(t, 'automations.summary.act.notifyDest', { name: names.destination?.(p.destinationId) || p.destinationId })
      }
      if (p.allUsers === true) return call(t, 'automations.summary.act.notifyAll')
      const people = named(strings(p.userIds), names.user)
      return people
        ? call(t, 'automations.summary.act.notifyUsers', { names: people })
        : call(t, 'automations.summary.act.notifySomeone')
    }
    case 'webhook':
      return call(t, 'automations.summary.act.webhook')
    case 'applySuggestions':
      return call(t, 'automations.summary.act.applySuggestions')
    default:
      return call(t, 'automations.summary.act.unknown', { type: action.type })
  }
}

/**
 * Plain-language description of a rule, e.g.
 * "When a document from Comcast is added, tag it Bills and notify Family ntfy".
 */
export function summarizeRule(rule: AutomationInput, names: SummaryNames, t: SummaryT): string {
  let when = whenPhrase(rule, names, t)
  const group = leaves(rule.conditions)
  let items = group.items
  if (
    rule.trigger.type === 'document.added' &&
    !rule.trigger.sources?.length &&
    group.op === 'and' &&
    items.length === 1 &&
    items[0]?.field === 'correspondent' &&
    items[0].operator === 'is'
  ) {
    const who = named(strings(items[0].value), names.correspondent)
    if (who) {
      when = call(t, 'automations.summary.addedFrom', { name: who })
      items = []
    }
  }
  const and = call(t, 'automations.summary.and')
  const conditions =
    items.length === 0
      ? ''
      : joinList(
          items.map((it) => conditionPhrase(it, names, t)),
          call(t, group.op === 'or' ? 'automations.summary.or' : 'automations.summary.and'),
        )
  const then = joinList(
    (rule.actions ?? []).map((a) => actionPhrase(a, names, t)),
    and,
  )
  if (!then) return when
  if (conditions) return call(t, 'automations.summary.sentenceIf', { when, conditions, then })
  return call(t, 'automations.summary.sentence', { when, then })
}
