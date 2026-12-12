import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { i18n } from '@/i18n'
import type { AIMatching } from '@/api/ai'
import MatchingCard from './MatchingCard.vue'

const base = (): AIMatching => ({
  autoApplyThreshold: 0.82,
  suggestThreshold: 0.6,
  targets: { tags: true, entities: true, senders: true, kinds: true, folders: false },
  allowCreateNew: true,
  useLanguageModel: true,
  maxCandidates: 8,
})

function mountCard(value: AIMatching) {
  return mount(MatchingCard, {
    props: { modelValue: value, 'onUpdate:modelValue': (v: AIMatching) => w.setProps({ modelValue: v }) },
    global: { plugins: [i18n] },
  })
}
let w: ReturnType<typeof mountCard>

describe('MatchingCard', () => {
  it('shows the thresholds as percentages', () => {
    w = mountCard(base())
    expect(w.get('[data-testid="ai-auto-value"]').text()).toBe('82%')
    expect(w.get('[data-testid="ai-suggest-value"]').text()).toBe('60%')
  })

  it('never lets the suggest threshold pass the auto-apply threshold', async () => {
    w = mountCard(base())
    await w.get('#ai-auto').setValue('0.5')
    expect(w.get('[data-testid="ai-auto-value"]').text()).toBe('50%')
    expect(w.get('[data-testid="ai-suggest-value"]').text()).toBe('50%')
    await w.get('#ai-suggest').setValue('0.9')
    expect(w.get('[data-testid="ai-auto-value"]').text()).toBe('90%')
  })
})
