import { flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/i18n'

const apply = vi.hoisted(() => vi.fn())
const notifySuccess = vi.hoisted(() => vi.fn())
const invalidate = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))
const role = vi.hoisted(() => ({ current: 'admin' as string }))

vi.mock('@/api/smart', async (orig) => ({ ...(await orig<typeof import('@/api/smart')>()), starterSet: { apply, preview: vi.fn() } }))
vi.mock('@/lib/notify', () => ({ notifySuccess, notifyError: vi.fn() }))
vi.mock('@/queries', () => ({
  useMe: () => ({ data: ref({ role: role.current }) }),
  queryClient: { invalidateQueries: invalidate },
  qk: { documentTypes: ['document-types'], tags: ['tags'] },
}))

import StarterSetButton from './StarterSetButton.vue'

function show() {
  return mount(StarterSetButton, { global: { plugins: [i18n] } })
}

beforeEach(() => {
  vi.clearAllMocks()
  role.current = 'admin'
})

describe('StarterSetButton', () => {
  it('adds the starter set and says how many were new', async () => {
    apply.mockResolvedValue({ added: 4, present: 27, kindsAdded: 2, tagsAdded: 2 })
    const wrapper = show()
    await wrapper.get('[data-testid="starter-set-add"]').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledOnce()
    expect(notifySuccess).toHaveBeenCalledWith('Added 4 kinds and tags')
    expect(invalidate).toHaveBeenCalled()
  })

  it('says nothing new when every name is already there', async () => {
    apply.mockResolvedValue({ added: 0, present: 31, kindsAdded: 0, tagsAdded: 0 })
    const wrapper = show()
    await wrapper.get('[data-testid="starter-set-add"]').trigger('click')
    await flushPromises()
    expect(notifySuccess).toHaveBeenCalledWith('Those kinds and tags are already in the archive')
  })

  it('stays hidden for someone who is not an administrator', () => {
    role.current = 'user'
    const wrapper = show()
    expect(wrapper.find('[data-testid="starter-set-add"]').exists()).toBe(false)
  })
})
