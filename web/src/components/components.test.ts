import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import { Inbox } from '@lucide/vue'
import { TooltipProvider } from 'reka-ui'
import EmptyState from './ui/EmptyState.vue'
import TagPill from './documents/TagPill.vue'
import Snippet from './documents/Snippet.vue'
import ViewSwitcher from './documents/ViewSwitcher.vue'
import Button from './ui/Button.vue'
import type { ViewMode } from '@/stores/preferences'

describe('TagPill', () => {
  it('renders the name and a safe color', () => {
    const w = mount(TagPill, { props: { name: 'Taxes', color: 'red;background:url(x)' } })
    expect(w.text()).toContain('Taxes')
    expect(w.html()).not.toContain('url(x)')
    expect(w.find('button').exists()).toBe(false)
  })

  it('emits remove from its labelled button', async () => {
    const w = mount(TagPill, { props: { name: 'Home', color: '#22c55e', removable: true } })
    const btn = w.get('button')
    expect(btn.attributes('aria-label')).toContain('Home')
    await btn.trigger('click')
    expect(w.emitted('remove')).toHaveLength(1)
  })
})

describe('EmptyState', () => {
  it('renders title, description and a single CTA slot', () => {
    const w = mount(EmptyState, {
      props: { icon: Inbox, title: 'Inbox zero', description: 'Nothing to sort.' },
      slots: { default: () => h(Button, () => 'Upload') },
    })
    expect(w.get('h3').text()).toBe('Inbox zero')
    expect(w.text()).toContain('Nothing to sort.')
    expect(w.findAll('button')).toHaveLength(1)
  })
})

describe('Snippet', () => {
  it('highlights matches with <mark> without injecting HTML', () => {
    const w = mount(Snippet, { props: { snippet: '<b>x</b> <mark>rent</mark> &amp; more' } })
    expect(w.findAll('mark').map((m) => m.text())).toEqual(['rent'])
    expect(w.find('b').exists()).toBe(false)
    expect(w.text()).toContain('<b>x</b>')
    expect(w.text()).toContain('& more')
  })
})

describe('ViewSwitcher', () => {
  const mountSwitcher = (props: Record<string, unknown>) => {
    const view = ref<ViewMode>('list')
    const w = mount(
      defineComponent(() => () =>
        h(TooltipProvider, () =>
          h(ViewSwitcher, { ...props, modelValue: view.value, 'onUpdate:modelValue': (v: ViewMode) => (view.value = v) }),
        ),
      ),
    )
    return { w, view }
  }

  it('offers folder, list, gallery, timeline, calendar, board and graph', () => {
    const { w } = mountSwitcher({})
    const radios = w.findAll('button[aria-label]')
    expect(radios.map((r) => r.attributes('aria-label'))).toEqual(['Folders', 'List', 'Gallery', 'Timeline', 'Calendar', 'Board', 'Graph'])
    expect(w.find('button[aria-pressed="true"]').attributes('aria-label')).toBe('List')
  })

  it('hides folders and coming-soon views when asked', async () => {
    const { w, view } = mountSwitcher({ allowFolders: false, showComingSoon: false })
    const radios = w.findAll('button[aria-label]')
    expect(radios.map((r) => r.attributes('aria-label'))).toEqual(['List', 'Gallery'])
    await radios[1]!.trigger('click')
    expect(view.value).toBe('gallery')
  })
})
