export type WorkflowColumn = 'inbox' | 'review' | 'filed'

export interface BoardDoc {
  status: string
  needsReview?: boolean
  folderId: string | null
  tagIds: readonly string[]
  fields?: Record<string, unknown>
}

export interface StatusField {
  id: string
  key: string
  name: string
  type: string
  options?: { choices?: string[] }
}

export interface BoardColumn {
  id: string
  /** Built-in label, resolved by the view. Field choices use `label` instead. */
  labelKey?: 'board.inbox' | 'board.review' | 'board.filed' | 'board.unpaid' | 'board.paid' | 'common.no' | 'common.yes'
  hintKey?: 'board.inboxHint' | 'board.reviewHint' | 'board.filedHint'
  label?: string
  value?: unknown
  droppable: boolean
}

export type BoardModel =
  | { kind: 'workflow'; columns: BoardColumn[] }
  | { kind: 'field'; fieldId: string; columns: BoardColumn[] }

const STATUS_NAME = /status|workflow|payment|stage|\bpaid\b|\bunpaid\b/i

function norm(value: string): string {
  return value.trim().toLowerCase()
}

function unpaidAndPaid(choices: readonly string[]): boolean {
  const set = new Set(choices.map(norm))
  return set.has('unpaid') && set.has('paid')
}

/** Unpaid before Paid, then any other choices in their original order. */
function orderChoices(choices: readonly string[]): string[] {
  let unpaid: string | undefined
  let paid: string | undefined
  const rest: string[] = []
  for (const choice of choices) {
    const key = norm(choice)
    if (key === 'unpaid' && unpaid === undefined) unpaid = choice
    else if (key === 'paid' && paid === undefined) paid = choice
    else rest.push(choice)
  }
  if (unpaid !== undefined && paid !== undefined) return [unpaid, paid, ...rest]
  return [...choices]
}

function choiceColumns(choices: readonly string[]): BoardColumn[] {
  const used = new Set<string>()
  return orderChoices(choices).map((choice, index) => {
    let id = choice
    if (used.has(id)) id = `${choice}-${index}`
    used.add(id)
    return { id, label: choice, value: choice, droppable: true }
  })
}

function isSelect(field: StatusField): boolean {
  return field.type === 'select' && (field.options?.choices?.length ?? 0) >= 2
}

/**
 * Prefer a select whose choices are Unpaid/Paid, then any status-like select,
 * then a status-like boolean. Anything else keeps the Inbox / To review / Filed board.
 */
export function boardModel(fields: readonly StatusField[]): BoardModel {
  const selects = fields.filter(isSelect)
  const paid = selects.find((field) => unpaidAndPaid(field.options?.choices ?? []))
  const named = selects.find((field) => STATUS_NAME.test(field.name) || STATUS_NAME.test(field.key))
  const select = paid ?? named
  if (select?.options?.choices) {
    return { kind: 'field', fieldId: select.id, columns: choiceColumns(select.options.choices) }
  }
  const flag = fields.find((field) => field.type === 'boolean' && (STATUS_NAME.test(field.name) || STATUS_NAME.test(field.key)))
  if (flag) {
    const paidLike = /paid|payment|unpaid/i.test(`${flag.name} ${flag.key}`)
    return {
      kind: 'field',
      fieldId: flag.id,
      columns: [
        { id: 'unpaid', labelKey: paidLike ? 'board.unpaid' : 'common.no', value: false, droppable: true },
        { id: 'paid', labelKey: paidLike ? 'board.paid' : 'common.yes', value: true, droppable: true },
      ],
    }
  }
  return {
    kind: 'workflow',
    columns: [
      { id: 'inbox', labelKey: 'board.inbox', hintKey: 'board.inboxHint', droppable: true },
      { id: 'review', labelKey: 'board.review', hintKey: 'board.reviewHint', droppable: false },
      { id: 'filed', labelKey: 'board.filed', hintKey: 'board.filedHint', droppable: true },
    ],
  }
}

/**
 * Default columns, first match wins:
 * processing or failed → To review; needs review, or no folder and no tags → Inbox;
 * a folder or tags → Filed.
 */
export function workflowColumn(doc: Pick<BoardDoc, 'status' | 'needsReview' | 'folderId' | 'tagIds'>): WorkflowColumn {
  if (doc.status === 'processing' || doc.status === 'failed') return 'review'
  if (doc.needsReview || (!doc.folderId && doc.tagIds.length === 0)) return 'inbox'
  return 'filed'
}

function sameValue(expected: unknown, actual: unknown): boolean {
  if (Object.is(expected, actual)) return true
  if (typeof expected === 'boolean') {
    if (expected) return actual === true || actual === 'true'
    return actual === false || actual == null || actual === '' || actual === 'false'
  }
  if (typeof expected === 'string' && typeof actual === 'string') return norm(expected) === norm(actual)
  return false
}

export function assignColumn(doc: BoardDoc, model: BoardModel): string {
  if (model.kind === 'workflow') return workflowColumn(doc)
  const raw = doc.fields?.[model.fieldId]
  const hit = model.columns.find((column) => sameValue(column.value, raw))
  return hit?.id ?? model.columns[0]?.id ?? 'inbox'
}

export interface WorkflowDrop {
  patch: { needsReview?: boolean; folderId?: string | null } | null
  /** The document still needs a folder before it counts as filed. */
  askFolder: boolean
}

/**
 * What a drop onto a workflow column should write.
 * Processing and failed documents stay in To review; that status isn't editable here.
 */
export function workflowDrop(
  target: WorkflowColumn,
  doc: Pick<BoardDoc, 'status' | 'needsReview' | 'folderId' | 'tagIds'>,
  fileFolderId: string | null,
): WorkflowDrop {
  if (target === 'review' || doc.status === 'processing' || doc.status === 'failed') {
    return { patch: null, askFolder: false }
  }
  if (target === 'inbox') return { patch: { needsReview: true }, askFolder: false }
  const placed = !!doc.folderId || doc.tagIds.length > 0
  if (!placed && fileFolderId) return { patch: { needsReview: false, folderId: fileFolderId }, askFolder: false }
  if (!placed) return { patch: doc.needsReview ? { needsReview: false } : null, askFolder: true }
  return { patch: { needsReview: false }, askFolder: false }
}

/** Cards in To review can't be dragged; their column is the processing state. */
export function canDrag(doc: Pick<BoardDoc, 'status'>, model: BoardModel): boolean {
  if (model.kind === 'field') return true
  return doc.status !== 'processing' && doc.status !== 'failed'
}
