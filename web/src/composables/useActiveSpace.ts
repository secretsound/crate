import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Space } from '@/api'
import { useMe } from '@/queries'
import { useSpaces, useSwitchSpace } from '@/queries/access'

/** The space switcher's state: which spaces exist and which one is active. */
export function useActiveSpace() {
  const { t } = useI18n()
  const me = useMe()
  const spaces = useSpaces()
  const switcher = useSwitchSpace()
  const list = computed<Space[]>(() => spaces.data.value?.items ?? [])
  const activeId = computed(() => spaces.data.value?.activeSpaceId ?? me.data.value?.activeSpaceId ?? null)
  const active = computed(() => list.value.find((s) => s.id === activeId.value) ?? null)
  const label = computed(() => (active.value ? spaceLabel(active.value, t) : t('access.spaces.all')))
  /** Only worth showing when there is more than one place to look. */
  const worthShowing = computed(() => list.value.length > 1)
  return { list, activeId, active, label, worthShowing, select: (id: string | null) => switcher.mutate(id) }
}

export function spaceLabel(s: Pick<Space, 'name' | 'kind'>, t: (k: string) => string): string {
  if (s.kind === 'personal') return t('access.spaces.personal')
  if (s.kind === 'household') return t('access.spaces.household')
  return s.name
}
