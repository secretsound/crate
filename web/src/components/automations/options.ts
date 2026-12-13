/** Trigger types in the order the rule builder shows them. */
export const TRIGGER_OPTIONS = [
  ['document.added', 'automations.triggerAdded'],
  ['document.processed', 'automations.triggerProcessed'],
  ['document.updated', 'automations.triggerUpdated'],
  ['document.tagged', 'automations.triggerTagged'],
  ['document.moved', 'automations.triggerMoved'],
  ['field.changed', 'automations.triggerField'],
  ['date.reached', 'automations.triggerDate'],
  ['schedule', 'automations.triggerSchedule'],
  ['processing.failed', 'automations.triggerFailed'],
  ['backup.failed', 'automations.triggerBackup'],
  ['storage.low', 'automations.triggerStorage'],
  ['integrity.failed', 'automations.triggerIntegrity'],
  ['gap.detected', 'automations.triggerGap'],
  ['retention.due', 'automations.triggerRetention'],
] as const

export const CONDITION_FIELDS = [
  ['source', 'automations.fieldSource'],
  ['folder', 'automations.fieldFolder'],
  ['tags', 'automations.fieldTags'],
  ['correspondent', 'automations.fieldCorrespondent'],
  ['documentType', 'automations.fieldType'],
  ['customField', 'automations.fieldCustom'],
  ['content', 'automations.fieldContent'],
  ['filename', 'automations.fieldFilename'],
  ['title', 'automations.fieldTitle'],
  ['mimeType', 'automations.fieldMime'],
  ['size', 'automations.fieldSize'],
  ['documentDate', 'automations.fieldDocumentDate'],
] as const

export const OPERATORS: Record<string, string[]> = {
  source: ['is', 'isNot'],
  folder: ['is', 'isNot', 'within', 'notWithin', 'isEmpty', 'isSet'],
  tags: ['any', 'all', 'none', 'isEmpty', 'isSet'],
  correspondent: ['is', 'isNot', 'isEmpty', 'isSet'],
  documentType: ['is', 'isNot', 'isEmpty', 'isSet'],
  customField: ['equals', 'notEquals', 'contains', 'gt', 'lt', 'before', 'after', 'withinNext', 'withinLast', 'isSet', 'isEmpty'],
  content: ['contains', 'notContains', 'matches', 'startsWith', 'endsWith', 'equals'],
  filename: ['contains', 'notContains', 'matches', 'startsWith', 'endsWith', 'equals'],
  title: ['contains', 'notContains', 'matches', 'startsWith', 'endsWith', 'equals'],
  mimeType: ['is', 'isNot', 'startsWith'],
  size: ['gt', 'lt'],
  documentDate: ['before', 'after', 'withinNext', 'withinLast', 'isSet', 'isEmpty'],
}

export const ACTION_OPTIONS = [
  ['addTags', 'automations.actAddTags'],
  ['removeTags', 'automations.actRemoveTags'],
  ['setFolder', 'automations.actFolder'],
  ['setCorrespondent', 'automations.actSender'],
  ['setDocumentType', 'automations.actKind'],
  ['setTitle', 'automations.actTitle'],
  ['addNote', 'automations.actNote'],
  ['notify', 'automations.actNotify'],
  ['webhook', 'automations.actWebhook'],
  ['applySuggestions', 'automations.actApplySuggestions'],
] as const

export const SOURCES = ['upload', 'email', 'consume', 'folder', 'cloud', 'webdav', 'api']

export const TEMPLATE_VARIABLES = [
  'document.title',
  'document.correspondent',
  'document.filename',
  'document.folder',
  'field.due_date',
  'link',
  'reminder.daysLeft',
  'reminder.date',
  'error',
  'count',
  'documents',
]

export const NO_VALUE = new Set(['isEmpty', 'isSet'])

export function defaultActionParams(type: string): Record<string, unknown> {
  switch (type) {
    case 'addTags':
    case 'removeTags':
      return { tagIds: [] }
    case 'setFolder':
      return { folderId: null }
    case 'setCorrespondent':
      return { correspondentId: null }
    case 'setDocumentType':
      return { documentTypeId: null }
    case 'setTitle':
      return { template: '{{document.correspondent}} — {{document.title}}' }
    case 'addNote':
      return { template: 'Noted on {{today}}' }
    case 'notify':
      return { userIds: [], title: '{{document.title}}', message: '{{link}}', priority: 'normal' }
    case 'webhook':
      return { url: 'https://', method: 'POST', bodyTemplate: '' }
    case 'applySuggestions':
      return {}
    default:
      return {}
  }
}

export const controlClass =
  'h-9 w-full min-w-0 rounded-lg border border-input bg-background px-2.5 text-sm text-foreground shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20 disabled:opacity-50'
