import { flushPromises, mount } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/i18n'

const api = vi.hoisted(() => ({ get: vi.fn(), save: vi.fn() }))
vi.mock('@/api/smart', async (orig) => ({ ...(await orig<typeof import('@/api/smart')>()), ocrEngines: api }))
vi.mock('@/queries', () => ({ queryClient: { setQueryData: vi.fn() } }))

import OcrRoutingCard from './OcrRoutingCard.vue'

const view = (over: Record<string, unknown> = {}) => ({
  engines: ['ocrmypdf'],
  minConfidence: 0.5,
  remoteUrl: '',
  visionMaxPages: 6,
  remoteTokenSet: false,
  available: { ocrmypdf: { ok: true }, vision: { ok: false, reason: 'AI is turned off' }, remote: { ok: false, reason: 'no endpoint address is set' } },
  ...over,
})

function show() {
  return mount(OcrRoutingCard, {
    attachTo: document.body,
    global: { plugins: [i18n, [VueQueryPlugin, { queryClient: new QueryClient({ defaultOptions: { queries: { retry: false } } }) }]] },
  })
}

beforeEach(() => {
  vi.clearAllMocks()
  document.body.innerHTML = ''
  api.get.mockResolvedValue(view())
  api.save.mockResolvedValue(view())
})

describe('OcrRoutingCard', () => {
  it('shows each engine with why it is or is not available', async () => {
    const w = show()
    await flushPromises()
    expect(w.get('[data-testid="ocr-status-ocrmypdf"]').text()).toBe('Ready')
    expect(w.get('[data-testid="ocr-status-vision"]').text()).toBe('AI is turned off')
    expect(w.find('#ocr-url').exists()).toBe(false)
  })

  it('saves the chain in the chosen order', async () => {
    const w = show()
    await flushPromises()
    // Switch on the vision model, then move it ahead of the built-in engine.
    await w.get('[data-testid="ocr-row-vision"] button[role="checkbox"]').trigger('click')
    await w.get('[data-testid="ocr-row-vision"] button[aria-label^="Move"]').trigger('click')
    await w.get('[data-testid="ocr-save"]').trigger('click')
    await flushPromises()
    expect(api.save).toHaveBeenCalledTimes(1)
    const body = api.save.mock.calls[0]![0]
    expect(body.engines).toEqual(['vision', 'ocrmypdf'])
    expect(body.minConfidence).toBe(0.5)
    expect(body.remoteToken).toBeUndefined()
  })

  it('asks for the remote address only when that engine is on and sends a typed token', async () => {
    api.get.mockResolvedValue(view({ engines: ['ocrmypdf', 'remote'], remoteUrl: 'http://127.0.0.1:9000/ocr' }))
    const w = show()
    await flushPromises()
    expect((w.get('#ocr-url').element as HTMLInputElement).value).toBe('http://127.0.0.1:9000/ocr')
    await w.get('#ocr-token').setValue('s3cret')
    await w.get('[data-testid="ocr-save"]').trigger('click')
    await flushPromises()
    expect(api.save.mock.calls[0]![0]).toMatchObject({ engines: ['ocrmypdf', 'remote'], remoteUrl: 'http://127.0.0.1:9000/ocr', remoteToken: 's3cret' })
  })

  it('blocks saving with no engine switched on', async () => {
    const w = show()
    await flushPromises()
    await w.get('[data-testid="ocr-row-ocrmypdf"] button[role="checkbox"]').trigger('click')
    expect(w.get('[data-testid="ocr-save"]').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('Switch on at least one engine.')
  })
})
