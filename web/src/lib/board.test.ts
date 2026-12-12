import { describe, expect, it } from 'vitest'
import { assignColumn, boardModel, canDrag, workflowColumn, workflowDrop, type BoardDoc, type StatusField } from './board'

function doc(partial: Partial<BoardDoc> = {}): BoardDoc {
  return {
    status: 'ready',
    needsReview: false,
    folderId: null,
    tagIds: [],
    ...partial,
  }
}

const color: StatusField = { id: 'c', key: 'color', name: 'Color', type: 'select', options: { choices: ['Red', 'Blue'] } }
const status: StatusField = { id: 's', key: 'status', name: 'Status', type: 'select', options: { choices: ['Open', 'Done'] } }
const pay: StatusField = { id: 'p', key: 'payment_status', name: 'Payment', type: 'select', options: { choices: ['Paid', 'Unpaid', 'Waived'] } }

describe('workflowColumn', () => {
  it('puts processing and failed documents in To review even when they are filed', () => {
    expect(workflowColumn(doc({ status: 'processing', folderId: 'fld', needsReview: true }))).toBe('review')
    expect(workflowColumn(doc({ status: 'failed', tagIds: ['tag'] }))).toBe('review')
  })

  it('puts needs-review and unfiled documents in Inbox', () => {
    expect(workflowColumn(doc({ needsReview: true, folderId: 'fld', tagIds: ['tag'] }))).toBe('inbox')
    expect(workflowColumn(doc())).toBe('inbox')
  })

  it('puts documents with a folder or tags in Filed', () => {
    expect(workflowColumn(doc({ folderId: 'fld' }))).toBe('filed')
    expect(workflowColumn(doc({ tagIds: ['tag'] }))).toBe('filed')
  })
})

describe('boardModel', () => {
  it('keeps the workflow columns when no status-like field exists', () => {
    const model = boardModel([color, { id: 'd', key: 'due_date', name: 'Due date', type: 'date' }])
    expect(model.kind).toBe('workflow')
    if (model.kind === 'workflow') expect(model.columns.map((column) => column.id)).toEqual(['inbox', 'review', 'filed'])
  })

  it('prefers Unpaid/Paid choices and orders Unpaid first', () => {
    const model = boardModel([status, pay])
    expect(model.kind).toBe('field')
    if (model.kind !== 'field') return
    expect(model.fieldId).toBe('p')
    expect(model.columns.map((column) => column.label)).toEqual(['Unpaid', 'Paid', 'Waived'])
  })

  it('uses a status select when nothing looks like a payment', () => {
    const model = boardModel([color, status])
    expect(model.kind).toBe('field')
    if (model.kind === 'field') expect(model.fieldId).toBe('s')
  })

  it('maps a paid boolean onto Unpaid and Paid', () => {
    const model = boardModel([{ id: 'b', key: 'paid', name: 'Paid', type: 'boolean' }])
    expect(model.kind).toBe('field')
    if (model.kind !== 'field') return
    expect(assignColumn(doc({ fields: {} }), model)).toBe('unpaid')
    expect(assignColumn(doc({ fields: { b: true } }), model)).toBe('paid')
    expect(assignColumn(doc({ fields: { b: 'false' } }), model)).toBe('unpaid')
  })
})

describe('workflowDrop', () => {
  it('marks a drop on Inbox as needing review', () => {
    expect(workflowDrop('inbox', doc({ folderId: 'fld' }), null)).toEqual({ patch: { needsReview: true }, askFolder: false })
  })

  it('files into the open folder, or asks when there is nowhere to put it', () => {
    expect(workflowDrop('filed', doc(), 'fld_taxes')).toEqual({
      patch: { needsReview: false, folderId: 'fld_taxes' },
      askFolder: false,
    })
    expect(workflowDrop('filed', doc(), null)).toEqual({ patch: null, askFolder: true })
    expect(workflowDrop('filed', doc({ tagIds: ['tag'], needsReview: true }), null)).toEqual({
      patch: { needsReview: false },
      askFolder: false,
    })
  })

  it('does not pretend a processing document can leave To review', () => {
    expect(workflowDrop('filed', doc({ status: 'processing' }), 'fld')).toEqual({ patch: null, askFolder: false })
    expect(workflowDrop('review', doc({ folderId: 'fld' }), null)).toEqual({ patch: null, askFolder: false })
    expect(canDrag(doc({ status: 'failed' }), boardModel([]))).toBe(false)
    expect(canDrag(doc(), boardModel([]))).toBe(true)
  })
})

describe('assignColumn', () => {
  it('reads the status field instead of the workflow', () => {
    const model = boardModel([pay])
    expect(assignColumn(doc({ status: 'failed', fields: { p: 'paid' } }), model)).toBe('Paid')
    expect(assignColumn(doc({ fields: {} }), model)).toBe('Unpaid')
  })
})
