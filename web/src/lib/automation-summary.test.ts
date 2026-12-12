import { describe, expect, it } from 'vitest'
import type { AutomationInput } from '@/api/automations'
import { i18n } from '@/i18n'
import { summarizeRule, type SummaryNames, type SummaryT } from './automation-summary'

const t = ((key: string, values?: Record<string, string | number>) =>
  String(i18n.global.t(key, values ?? {}))) as SummaryT

const names: SummaryNames = {
  tag: (id) => ({ tag_bills: 'Bills', tag_tax: 'Tax' })[id] ?? id,
  folder: (id) => ({ fld_finance: 'Finance', fld_taxes: 'Taxes' })[id] ?? id,
  correspondent: (id) => ({ cor_comcast: 'Comcast' })[id] ?? id,
  documentType: (id) => ({ dt_invoice: 'Invoice' })[id] ?? id,
  user: (id) => ({ u1: 'Luke' })[id] ?? id,
  destination: (id) => ({ d1: 'Family ntfy' })[id] ?? id,
  field: (key) => ({ expiry_date: 'Expiry date', documentDate: 'the document date' })[key] ?? key,
}

function rule(partial: Partial<AutomationInput> & Pick<AutomationInput, 'trigger' | 'actions'>): AutomationInput {
  return {
    name: 'Rule',
    description: '',
    enabled: true,
    conditions: { op: 'and', items: [] },
    ...partial,
  }
}

describe('summarizeRule', () => {
  it('describes a sender, a tag and a notification', () => {
    const sentence = summarizeRule(
      rule({
        trigger: { type: 'document.added' },
        conditions: { op: 'and', items: [{ field: 'correspondent', operator: 'is', value: ['cor_comcast'] }] },
        actions: [
          { type: 'addTags', params: { tagIds: ['tag_bills'] } },
          { type: 'notify', params: { destinationId: 'd1' } },
        ],
      }),
      names,
      t,
    )
    expect(sentence).toBe('When a document from Comcast is added, tag it Bills and notify Family ntfy')
  })

  it('describes a date reminder', () => {
    const sentence = summarizeRule(
      rule({
        trigger: { type: 'date.reached', field: 'expiry_date', offset: '-30d' },
        actions: [{ type: 'notify', params: { allUsers: true } }],
      }),
      names,
      t,
    )
    expect(sentence).toBe('30 days before Expiry date, notify everyone')
  })

  it('describes a weekly digest', () => {
    const sentence = summarizeRule(
      rule({
        trigger: { type: 'schedule', cron: '0 8 * * 1', mode: 'digest' },
        actions: [{ type: 'notify', params: { userIds: ['u1'] } }],
      }),
      names,
      t,
    )
    expect(sentence).toBe('Every Monday at 08:00, with a digest of new documents, notify Luke')
  })

  it('joins OR conditions', () => {
    const sentence = summarizeRule(
      rule({
        trigger: { type: 'document.updated' },
        conditions: {
          op: 'or',
          items: [
            { field: 'source', operator: 'is', value: ['email'] },
            { field: 'tags', operator: 'any', value: ['tag_tax'] },
          ],
        },
        actions: [{ type: 'addNote', params: { template: 'checked' } }],
      }),
      names,
      t,
    )
    expect(sentence).toBe('When a document is updated, if it came in by email or it has Tax, add a note')
  })

  it('describes a move into a folder tree', () => {
    const sentence = summarizeRule(
      rule({
        trigger: { type: 'document.moved', folderId: 'fld_finance', includeSubfolders: true },
        actions: [{ type: 'setFolder', params: { folderId: 'fld_taxes' } }],
      }),
      names,
      t,
    )
    expect(sentence).toBe('When a document is moved into Finance or a subfolder, move it to Taxes')
  })
})
