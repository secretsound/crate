import { flushPromises, mount } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/i18n'

const api = vi.hoisted(() => ({ get: vi.fn(), save: vi.fn() }))
vi.mock('@/api/smart', async (orig) => ({ ...(await orig<typeof import('@/api/smart')>()), voiceSettings: api }))
vi.mock('@/queries', () => ({ queryClient: { setQueryData: vi.fn() } }))

import VoiceMemoCard from './VoiceMemoCard.vue'

const view = (over: Record<string, unknown> = {}) => ({ baseUrl: '', model: '', language: '', hasKey: false, configured: false, ...over })

function show() {
  return mount(VoiceMemoCard, {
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

describe('VoiceMemoCard', () => {
  it('says memos are kept without text when nothing is set up', async () => {
    const w = show()
    await flushPromises()
    expect(w.get('[data-testid="voice-status"]').text()).toContain('stored safely')
  })

  it('saves the endpoint and only sends a key that was typed', async () => {
    const w = show()
    await flushPromises()
    await w.get('#voice-url').setValue(' http://127.0.0.1:8000/v1 ')
    await w.get('#voice-model').setValue('whisper-1')
    await w.get('[data-testid="voice-save"]').trigger('click')
    await flushPromises()
    expect(api.save).toHaveBeenCalledWith({ baseUrl: 'http://127.0.0.1:8000/v1', model: 'whisper-1', language: '' })

    await w.get('#voice-key').setValue('sk-1')
    await w.get('[data-testid="voice-save"]').trigger('click')
    await flushPromises()
    expect(api.save.mock.calls[1]![0].apiKey).toBe('sk-1')
  })

  it('shows the on state and why sending is blocked', async () => {
    api.get.mockResolvedValue(view({ configured: true, hasKey: true, baseUrl: 'http://x/v1', model: 'm', blocked: 'the transcription service refused this address' }))
    const w = show()
    await flushPromises()
    expect(w.get('[data-testid="voice-status"]').text()).toContain('Transcription is on')
    expect(w.get('[data-testid="voice-blocked"]').text()).toContain('refused')
    expect((w.get('#voice-key').element as HTMLInputElement).placeholder).toContain('stored')
  })
})
