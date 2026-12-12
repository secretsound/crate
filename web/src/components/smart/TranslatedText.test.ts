import { flushPromises, mount } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/i18n'
import type { DocumentTranslations, Translation } from '@/api/smart'

const api = vi.hoisted(() => ({ list: vi.fn(), get: vi.fn(), start: vi.fn(), remove: vi.fn() }))
vi.mock('@/api/smart', async (orig) => ({ ...(await orig<typeof import('@/api/smart')>()), translations: api }))
vi.mock('@/queries', async () => {
  const { QueryClient } = await import('@tanstack/vue-query')
  return { queryClient: new QueryClient() }
})

import TranslatedText from './TranslatedText.vue'

const tr = (over: Partial<Translation> = {}): Translation => ({
  id: 't1',
  documentId: 'd1',
  language: 'en',
  status: 'ready',
  progress: 100,
  model: 'm',
  indexed: true,
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  ...over,
})

async function mountIt(list: DocumentTranslations) {
  api.list.mockResolvedValue(list)
  api.get.mockResolvedValue(tr({ content: 'The rent is 1200 euros.' }))
  const w = mount(TranslatedText, {
    props: { docId: 'd1', text: 'Die Miete beträgt 1200 Euro.' },
    global: { plugins: [i18n, [VueQueryPlugin, { queryClient: new QueryClient({ defaultOptions: { queries: { retry: false } } }) }]] },
  })
  await flushPromises()
  return w
}

beforeEach(() => vi.clearAllMocks())

describe('TranslatedText', () => {
  it('starts a translation in the chosen language', async () => {
    const w = await mountIt({ state: 'available', translations: [] })
    expect(w.get('[data-testid="original-text"]').text()).toContain('Miete')
    api.start.mockResolvedValue(tr({ status: 'running', progress: 0 }))
    await w.get('[data-testid="translate-language"]').setValue('fr')
    await w.get('[data-testid="translate-start"]').trigger('click')
    expect(api.start).toHaveBeenCalledWith('d1', 'fr')
  })

  it('shows progress while a translation runs', async () => {
    const w = await mountIt({ state: 'available', translations: [tr({ status: 'running', progress: 40 })] })
    expect(w.get('[data-testid="translate-progress"]').text()).toContain('40%')
    expect(w.get('[data-testid="translate-start"]').attributes('disabled')).toBeDefined()
  })

  it('shows a ready translation next to the original', async () => {
    const w = await mountIt({ state: 'available', translations: [tr()] })
    const side = w.findAll('button').find((b) => b.text() === 'Side by side')!
    await side.trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="original-text"]').text()).toContain('Miete')
    expect(w.get('[data-testid="translated-text"]').text()).toBe('The rent is 1200 euros.')
  })

  it('explains why translating is unavailable', async () => {
    const w = await mountIt({ state: 'disabled', translations: [] })
    expect(w.get('[data-testid="translate-note"]').text()).toContain('Turn on AI')
    expect(w.find('[data-testid="translate-start"]').exists()).toBe(false)
  })
})
