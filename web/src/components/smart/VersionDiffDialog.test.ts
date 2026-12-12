import { flushPromises, mount } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/i18n'

const api = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/api/smart', async (orig) => ({ ...(await orig<typeof import('@/api/smart')>()), versionTexts: api }))

import VersionDiffDialog from './VersionDiffDialog.vue'

async function show(texts: Record<number, { available: boolean; text: string }>) {
  api.get.mockImplementation((_id: string, version: number) => Promise.resolve({ version, ...texts[version] }))
  const w = mount(VersionDiffDialog, {
    props: { docId: 'd1', from: 1, to: 2, open: true },
    attachTo: document.body,
    global: { plugins: [i18n, [VueQueryPlugin, { queryClient: new QueryClient({ defaultOptions: { queries: { retry: false } } }) }]] },
  })
  await flushPromises()
  return w
}

beforeEach(() => {
  vi.clearAllMocks()
  document.body.innerHTML = ''
})

describe('VersionDiffDialog', () => {
  it('marks added and removed words', async () => {
    await show({ 1: { available: true, text: 'Rent is 1000 euros' }, 2: { available: true, text: 'Rent is 1200 euros' } })
    expect(document.querySelector('del')?.textContent).toBe('1000')
    expect(document.querySelector('ins')?.textContent).toBe('1200')
    expect(document.querySelector('[data-testid="version-diff-stats"]')?.textContent).toContain('1 words added')
  })

  it('says so when the texts match', async () => {
    await show({ 1: { available: true, text: 'Same text' }, 2: { available: true, text: 'Same text' } })
    expect(document.querySelector('ins, del')).toBeNull()
    expect(document.body.textContent).toContain('The text is the same in both versions.')
  })

  it('explains when an earlier text was not kept', async () => {
    await show({ 1: { available: false, text: '' }, 2: { available: true, text: 'Now' } })
    expect(document.querySelector('[data-testid="version-diff-missing"]')).not.toBeNull()
  })
})
