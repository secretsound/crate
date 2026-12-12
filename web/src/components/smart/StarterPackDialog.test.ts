import { flushPromises, mount } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/i18n'

const api = vi.hoisted(() => ({ list: vi.fn(), preview: vi.fn(), apply: vi.fn() }))
vi.mock('@/api/smart', async (orig) => ({ ...(await orig<typeof import('@/api/smart')>()), starterPacks: api }))
vi.mock('@/queries', () => ({ queryClient: { invalidateQueries: vi.fn().mockResolvedValue(undefined) } }))

import StarterPackDialog from './StarterPackDialog.vue'

const packs = [
  { id: 'us', name: 'United States', description: 'US things', country: 'US' },
  { id: 'de', name: 'Deutschland', description: 'DE things', country: 'DE' },
]
const preview = (over: Record<string, unknown> = {}) => ({
  ...packs[0],
  folders: [{ name: 'Banking', exists: true }, { name: 'Taxes/Federal', exists: false }],
  kinds: [{ name: 'W-2', exists: false }],
  fields: [{ name: 'Amount', exists: false }],
  tags: [],
  new: 3,
  existing: 1,
  ...over,
})

function show() {
  return mount(StarterPackDialog, {
    props: { open: true },
    attachTo: document.body,
    global: { plugins: [i18n, [VueQueryPlugin, { queryClient: new QueryClient({ defaultOptions: { queries: { retry: false } } }) }]] },
  })
}
const q = (id: string) => document.querySelector(`[data-testid="${id}"]`) as HTMLElement | null

beforeEach(() => {
  vi.clearAllMocks()
  document.body.innerHTML = ''
  api.list.mockResolvedValue({ items: packs, applied: ['de'] })
})

describe('StarterPackDialog', () => {
  it('previews a pack before anything is applied and flags what exists', async () => {
    api.preview.mockResolvedValue(preview())
    show()
    await flushPromises()
    expect(q('pack-de')?.textContent).toContain('Applied')
    q('pack-us')!.click()
    await flushPromises()
    expect(api.preview).toHaveBeenCalledWith('us')
    expect(q('pack-preview')?.textContent).toContain('3 new, 1 already in your archive.')
    expect(q('pack-preview')?.textContent).toContain('Already there')
    expect(api.apply).not.toHaveBeenCalled()
  })

  it('applies the chosen pack', async () => {
    api.preview.mockResolvedValue(preview())
    api.apply.mockResolvedValue({ results: { kinds: { created: 1, updated: 0, skipped: 0 } } })
    show()
    await flushPromises()
    q('pack-us')!.click()
    await flushPromises()
    q('pack-apply')!.click()
    await flushPromises()
    expect(api.apply).toHaveBeenCalledWith('us')
  })

  it('disables apply when the pack is already fully there', async () => {
    api.preview.mockResolvedValue(preview({ new: 0, existing: 4 }))
    show()
    await flushPromises()
    q('pack-us')!.click()
    await flushPromises()
    expect(q('pack-apply')?.hasAttribute('disabled')).toBe(true)
  })
})
