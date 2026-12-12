import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/i18n'
import type { PiiReport } from '@/api/smart'

const api = vi.hoisted(() => ({ redact: vi.fn() }))
vi.mock('@/api/smart', async (orig) => ({ ...(await orig<typeof import('@/api/smart')>()), pii: { get: vi.fn(), redact: api.redact } }))

import PiiDialog from './PiiDialog.vue'

const box = (y: number) => ({ x: 0.1, y, w: 0.3, h: 0.02 })
const report: PiiReport = {
  mode: 'boxes',
  redactable: true,
  findings: [
    { kind: 'card', preview: '•••• 1111', page: 1, boxes: [box(0.1)] },
    { kind: 'email', preview: 'j•••@example.com', page: 2, boxes: [box(0.3)] },
  ],
}

function show(r: PiiReport | undefined, extra: Record<string, unknown> = {}) {
  return mount(PiiDialog, { props: { docId: 'd1', open: true, mask: false, report: r, ...extra }, attachTo: document.body, global: { plugins: [i18n] } })
}
const q = (id: string) => document.querySelector(`[data-testid="${id}"]`) as HTMLElement | null

beforeEach(() => {
  vi.clearAllMocks()
  document.body.innerHTML = ''
})

describe('PiiDialog', () => {
  it('lists hints per finding with counts, never raw values', async () => {
    show(report)
    await flushPromises()
    expect(document.body.textContent).toContain('•••• 1111')
    expect(document.body.textContent).toContain('j•••@example.com')
    expect(q('pii-counts')?.textContent).toContain('Card number: 1')
    expect(q('pii-mask-toggle')).not.toBeNull()
  })

  it('says so when nothing was found', async () => {
    show({ ...report, findings: [] })
    await flushPromises()
    expect(q('pii-none')).not.toBeNull()
    expect(q('pii-redact')).toBeNull()
  })

  it('explains text-only results and offers no masking or redaction', async () => {
    show({ mode: 'text', redactable: false, findings: [{ kind: 'ssn', preview: '•••-••-6789', page: 0, boxes: [] }] })
    await flushPromises()
    expect(q('pii-text-only')).not.toBeNull()
    expect(q('pii-mask-toggle')).toBeNull()
    expect(q('pii-redact')).toBeNull()
  })

  it('disables redaction when the server cannot rasterize', async () => {
    show({ ...report, redactable: false })
    await flushPromises()
    expect(q('pii-no-redact')).not.toBeNull()
    expect(q('pii-redact')?.hasAttribute('disabled')).toBe(true)
  })

  it('redacts only after a confirm step and sends every box', async () => {
    api.redact.mockResolvedValue({})
    show(report)
    await flushPromises()
    q('pii-redact')!.click()
    await flushPromises()
    expect(api.redact).not.toHaveBeenCalled()
    q('pii-confirm')!.click()
    await flushPromises()
    expect(api.redact).toHaveBeenCalledWith('d1', [
      { page: 1, x: 0.1, y: 0.1, w: 0.3, h: 0.02 },
      { page: 2, x: 0.1, y: 0.3, w: 0.3, h: 0.02 },
    ])
  })
})
