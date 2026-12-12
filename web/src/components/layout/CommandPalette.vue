<script setup lang="ts">
import { DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle, VisuallyHidden } from 'reka-ui'
import {
  ArrowRight,
  CalendarRange,
  FileText,
  Folder,
  FolderPlus,
  Home,
  Inbox,
  Keyboard,
  MessageCircle,
  Moon,
  Search,
  Settings,
  Sun,
  Tag,
  Upload,
} from '@lucide/vue'
import { refDebounced } from '@vueuse/core'
import { computed, nextTick, ref, watch, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Kbd from '@/components/ui/Kbd.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { useFolders, useSearch, useTags } from '@/queries'
import { folderLabel } from '@/lib/folder-tree'
import { safeColor } from '@/lib/palette'
import { usePreferences } from '@/stores/preferences'
import { useUi } from '@/stores/ui'
import { cn } from '@/lib/utils'
import { useNavSections } from './nav'

interface PaletteItem {
  id: string
  group: string
  label: string
  hint?: string
  icon: Component
  color?: string
  keywords?: string
  run: () => void
}

const { t } = useI18n()
const ui = useUi()
const prefs = usePreferences()
const router = useRouter()
const folders = useFolders()
const tags = useTags()
const nav = useNavSections()

const query = ref('')
const debounced = refDebounced(query, 180)
const active = ref(0)
const input = ref<HTMLInputElement>()
const list = ref<HTMLElement>()

const searchParams = computed(() => ({ q: debounced.value.trim().length >= 2 ? debounced.value.trim() : '', limit: 6 }))
const docSearch = useSearch(searchParams)

watch(
  () => ui.paletteOpen,
  async (open) => {
    if (!open) return
    query.value = ''
    active.value = 0
    await nextTick()
    input.value?.focus()
  },
)

function go(to: string) {
  void router.push(to)
}

const staticItems = computed<PaletteItem[]>(() => [
  { id: 'a-upload', group: 'actions', label: t('palette.uploadFiles'), icon: Upload, run: () => ui.openFilePicker() },
  { id: 'a-folder', group: 'actions', label: t('palette.newFolder'), icon: FolderPlus, run: () => ui.requestNewFolder() },
  {
    id: 'a-theme',
    group: 'actions',
    label: t('palette.toggleTheme', { mode: prefs.isDark ? t('topbar.themeLight') : t('topbar.themeDark') }),
    icon: prefs.isDark ? Sun : Moon,
    keywords: 'dark light mode appearance',
    run: () => prefs.toggleTheme(),
  },
  { id: 'a-keys', group: 'actions', label: t('palette.shortcuts'), icon: Keyboard, keywords: 'help keyboard', run: () => (ui.shortcutsOpen = true) },
  { id: 'p-home', group: 'pages', label: t('nav.home'), icon: Home, keywords: 'dashboard', run: () => go('/') },
  { id: 'p-inbox', group: 'pages', label: t('nav.inbox'), icon: Inbox, keywords: 'unfiled', run: () => go('/inbox') },
  { id: 'p-folders', group: 'pages', label: t('nav.folders'), icon: Folder, run: () => go('/folders') },
  { id: 'p-search', group: 'pages', label: t('nav.search'), icon: Search, run: () => go('/search') },
  { id: 'p-ask', group: 'pages', label: t('nav.ask'), icon: MessageCircle, keywords: 'chat ask archive ai', run: () => go('/ask') },
  ...navPages.value,
  { id: 'p-year', group: 'pages', label: t('smart.year.navTitle'), icon: CalendarRange, keywords: 'recap annual summary spend wrapped statistics', run: () => go(`/year-in-review/${new Date().getFullYear()}`) },
  { id: 'p-settings', group: 'pages', label: t('nav.settings'), icon: Settings, keywords: 'preferences theme accent password account', run: () => go('/settings') },
])

// Every sidebar section entry is a palette page; these add search words.
const NAV_KEYWORDS: Record<string, string> = {
  documents: 'library everything browse',
  trash: 'deleted restore',
  tags: 'labels',
  entities: 'people persons family pets cats dogs vehicles cars homes properties',
  correspondents: 'correspondents from senders',
  kinds: 'document types',
  sources: 'email cloud webdav ftp upload links scanners',
  automations: 'rules workflows',
  fields: 'custom fields metadata',
  duplicates: 'dupes similar',
  gaps: 'missing documents statements renewals overdue',
  notifications: 'destinations push email webhook ntfy',
  'api-tokens': 'api tokens mcp connect claude bearer scripts keys',
  ai: 'ai models ollama openai anthropic embedding matching thresholds assistant',
  users: 'accounts members admin add user invite',
  jobs: 'queue processing failed retry',
  system: 'status health ocr version',
  data: 'import export backup settings file pdf passwords',
}
const navPages = computed<PaletteItem[]>(() =>
  nav.sections.value
    .flatMap((section) => section.items)
    .map((item) => ({
      id: `p-${item.id}`,
      group: 'pages',
      label: item.label,
      icon: item.icon,
      keywords: NAV_KEYWORDS[item.id],
      run: () => go(item.to),
    })),
)

const folderItems = computed<PaletteItem[]>(() => {
  const all = folders.data.value ?? []
  return all.map((f) => ({
    id: `f-${f.id}`,
    group: 'folders',
    label: f.name,
    hint: f.parentId ? folderLabel(all, f.parentId) : undefined,
    icon: Folder,
    run: () => go(`/folders/${f.id}`),
  }))
})

const tagItems = computed<PaletteItem[]>(() =>
  (tags.data.value ?? []).map((tag) => ({
    id: `t-${tag.id}`,
    group: 'tags',
    label: tag.name,
    icon: Tag,
    color: safeColor(tag.color),
    run: () => go(`/documents?tag=${tag.id}`),
  })),
)

function matches(item: PaletteItem, q: string) {
  const hay = `${item.label} ${item.hint ?? ''} ${item.keywords ?? ''}`.toLowerCase()
  return q
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((w) => hay.includes(w))
}

const GROUP_ORDER = ['actions', 'pages', 'folders', 'tags', 'documents']

const items = computed<PaletteItem[]>(() => {
  const q = query.value.trim()
  if (!q) return staticItems.value
  const out = [...staticItems.value, ...folderItems.value, ...tagItems.value].filter((i) => matches(i, q))
  const limited: PaletteItem[] = []
  const perGroup: Record<string, number> = {}
  for (const item of out) {
    perGroup[item.group] = (perGroup[item.group] ?? 0) + 1
    if (perGroup[item.group]! <= 5) limited.push(item)
  }
  limited.push({
    id: 'search-all',
    group: 'documents',
    label: t('palette.searchFor', { query: q }),
    icon: Search,
    run: () => go(`/search?q=${encodeURIComponent(q)}`),
  })
  for (const hit of docSearch.data.value?.items ?? []) {
    limited.push({
      id: `d-${hit.document.id}`,
      group: 'documents',
      label: hit.document.title || hit.document.originalFilename,
      icon: FileText,
      run: () => go(`/documents/${hit.document.id}`),
    })
  }
  return limited.sort((a, b) => GROUP_ORDER.indexOf(a.group) - GROUP_ORDER.indexOf(b.group))
})

const grouped = computed(() => {
  const groups: { id: string; items: { item: PaletteItem; index: number }[] }[] = []
  items.value.forEach((item, index) => {
    let g = groups.find((x) => x.id === item.group)
    if (!g) groups.push((g = { id: item.group, items: [] }))
    g.items.push({ item, index })
  })
  return groups
})

watch(items, () => {
  if (active.value >= items.value.length) active.value = 0
})
watch(query, () => (active.value = 0))

function scrollActive() {
  void nextTick(() => list.value?.querySelector(`[data-index="${active.value}"]`)?.scrollIntoView({ block: 'nearest' }))
}

function onKeydown(e: KeyboardEvent) {
  const n = items.value.length
  if (!n) return
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    active.value = (active.value + 1) % n
    scrollActive()
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    active.value = (active.value - 1 + n) % n
    scrollActive()
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const item = items.value[active.value]
    if (item) run(item)
  }
}

function run(item: PaletteItem) {
  ui.paletteOpen = false
  // let the dialog close (and restore focus) before running the action
  setTimeout(() => item.run(), 0)
}
</script>

<template>
  <DialogRoot v-model:open="ui.paletteOpen">
    <DialogPortal>
      <DialogOverlay
        class="fixed inset-0 z-50 bg-overlay data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 duration-150"
      />
      <DialogContent
        class="fixed top-[10vh] left-1/2 z-50 flex max-h-[min(32rem,80vh)] w-[calc(100%-1.5rem)] max-w-xl -translate-x-1/2 flex-col overflow-hidden rounded-xl border border-border bg-popover shadow-lg outline-none data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-[0.98] data-[state=closed]:animate-out data-[state=closed]:fade-out-0 duration-150"
        @open-auto-focus.prevent
      >
        <VisuallyHidden>
          <DialogTitle>{{ t('palette.label') }}</DialogTitle>
          <DialogDescription>{{ t('palette.description') }}</DialogDescription>
        </VisuallyHidden>
        <div class="flex h-12 shrink-0 items-center gap-2.5 border-b border-border px-4">
          <Search class="size-4 shrink-0 text-muted-foreground" />
          <input
            ref="input"
            v-model="query"
            role="combobox"
            aria-expanded="true"
            aria-controls="palette-list"
            aria-autocomplete="list"
            :aria-activedescendant="items[active] ? `palette-${items[active]!.id}` : undefined"
            :placeholder="t('palette.placeholder')"
            class="h-full flex-1 bg-transparent text-[15px] outline-none placeholder:text-subtle-foreground"
            @keydown="onKeydown"
          />
          <Spinner v-if="docSearch.isFetching.value" class="size-4 text-muted-foreground" />
        </div>
        <div id="palette-list" ref="list" role="listbox" :aria-label="t('palette.label')" class="flex-1 overflow-y-auto p-1.5 scrollbar-thin">
          <div v-if="!items.length" class="px-4 py-10 text-center text-sm text-muted-foreground">
            {{ t('palette.noResults', { query }) }}
          </div>
          <div v-for="group in grouped" :key="group.id" role="group" :aria-labelledby="`palette-g-${group.id}`" class="mb-1">
            <div :id="`palette-g-${group.id}`" class="px-2.5 pt-2 pb-1 text-xs font-medium text-muted-foreground">
              {{ t(`palette.${group.id}`) }}
            </div>
            <div
              v-for="{ item, index } in group.items"
              :id="`palette-${item.id}`"
              :key="item.id"
              role="option"
              :aria-selected="index === active"
              :data-index="index"
              :class="
                cn(
                  'flex h-10 cursor-default items-center gap-3 rounded-lg px-2.5 text-sm',
                  index === active ? 'bg-hover text-foreground' : 'text-foreground/85',
                )
              "
              @mousemove="active = index"
              @click="run(item)"
            >
              <span v-if="item.color" class="size-2.5 shrink-0 rounded-full" :style="{ background: item.color }" />
              <component :is="item.icon" v-else class="size-4 shrink-0 text-muted-foreground" />
              <span class="truncate">{{ item.label }}</span>
              <span v-if="item.hint" class="truncate text-xs text-subtle-foreground">{{ item.hint }}</span>
              <ArrowRight v-if="index === active" class="ml-auto size-3.5 shrink-0 text-muted-foreground" />
            </div>
          </div>
        </div>
        <div class="hidden h-9 shrink-0 items-center gap-4 border-t border-border px-4 text-xs text-muted-foreground sm:flex">
          <span class="flex items-center gap-1"><Kbd>↑</Kbd><Kbd>↓</Kbd> {{ t('palette.navigate') }}</span>
          <span class="flex items-center gap-1"><Kbd>↵</Kbd> {{ t('palette.select') }}</span>
          <span class="flex items-center gap-1"><Kbd>Esc</Kbd> {{ t('palette.dismiss') }}</span>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
