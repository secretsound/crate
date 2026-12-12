import { defineStore } from 'pinia'
import { useLocalStorage, usePreferredDark } from '@vueuse/core'
import { computed, watchEffect } from 'vue'
import { ACCENTS, type Accent } from '@/lib/palette'

export type Theme = 'light' | 'dark' | 'system'
export type ViewMode = 'folders' | 'list' | 'gallery' | 'timeline' | 'calendar' | 'board' | 'graph'
export type Layout = 'grid' | 'list'

export const TABLE_COLUMNS = [
  'from',
  'kind',
  'tags',
  'entities',
  'folder',
  'documentDate',
  'createdAt',
  'size',
  'pages',
  'asn',
  'status',
] as const
export type TableColumn = (typeof TABLE_COLUMNS)[number]
export const DEFAULT_COLUMNS: TableColumn[] = ['from', 'kind', 'tags', 'entities', 'documentDate', 'createdAt']

const raw = { serializer: { read: (v: string) => v, write: (v: string) => v } }

export const usePreferences = defineStore('preferences', () => {
  const theme = useLocalStorage<Theme>('crate:theme', 'system', raw as never)
  const accent = useLocalStorage<Accent>('crate:accent', 'indigo', raw as never)
  const sidebarCollapsed = useLocalStorage('crate:sidebar-collapsed', false)
  const viewByLocation = useLocalStorage<Record<string, ViewMode>>('crate:views', {})
  const layoutByLocation = useLocalStorage<Record<string, Layout>>('crate:layouts', {})
  const tableColumns = useLocalStorage<TableColumn[]>('crate:columns', [...DEFAULT_COLUMNS])
  const fieldColumns = useLocalStorage<string[]>('crate:field-columns', [])
  const expandedFolders = useLocalStorage<string[]>('crate:expanded-folders', [])
  const checklistDismissed = useLocalStorage('crate:checklist-dismissed', false)
  const installDismissed = useLocalStorage('crate:install-done', false)

  const prefersDark = usePreferredDark()
  const isDark = computed(() => theme.value === 'dark' || (theme.value === 'system' && prefersDark.value))

  watchEffect(() => {
    if (typeof document === 'undefined') return
    const el = document.documentElement
    el.classList.toggle('dark', isDark.value)
    el.dataset.accent = ACCENTS.includes(accent.value) ? accent.value : 'indigo'
    document
      .querySelectorAll('meta[name="theme-color"]')
      .forEach((m) => m.setAttribute('content', isDark.value ? '#09090b' : '#ffffff'))
  })

  function toggleTheme() {
    theme.value = isDark.value ? 'light' : 'dark'
  }

  function viewFor(location: string, fallback: ViewMode): ViewMode {
    return viewByLocation.value[location] ?? fallback
  }

  function setView(location: string, view: ViewMode) {
    viewByLocation.value = { ...viewByLocation.value, [location]: view }
  }

  function layoutFor(location: string): Layout {
    return layoutByLocation.value[location] ?? 'grid'
  }

  function setLayout(location: string, layout: Layout) {
    layoutByLocation.value = { ...layoutByLocation.value, [location]: layout }
  }

  function isExpanded(id: string) {
    return expandedFolders.value.includes(id)
  }

  function setExpanded(id: string, open: boolean) {
    const set = new Set(expandedFolders.value)
    if (open) set.add(id)
    else set.delete(id)
    expandedFolders.value = [...set]
  }

  return {
    theme,
    accent,
    isDark,
    sidebarCollapsed,
    tableColumns,
    fieldColumns,
    expandedFolders,
    checklistDismissed,
    installDismissed,
    toggleTheme,
    viewFor,
    setView,
    layoutFor,
    setLayout,
    isExpanded,
    setExpanded,
  }
})
