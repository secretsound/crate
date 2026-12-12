<script setup lang="ts">
import { History, Search, SearchX, SlidersHorizontal, X } from '@lucide/vue'
import { useLocalStorage, watchDebounced } from '@vueuse/core'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Spinner from '@/components/ui/Spinner.vue'
import DocumentThumb from '@/components/documents/DocumentThumb.vue'
import TagPill from '@/components/documents/TagPill.vue'
import Snippet from '@/components/documents/Snippet.vue'
import FacetList from '@/components/documents/FacetList.vue'
import type { Facet } from '@/components/documents/types'
import { useDocLookups } from '@/components/documents/useDocLookups'
import { useSearch } from '@/queries'
import {
  activeFilterPrefix,
  formatFilter,
  hasFilter,
  parseQuery,
  removeFilter,
  toggleFilter,
  type FilterKey,
} from '@/lib/query-syntax'
import { formatDate } from '@/lib/format'
import { safeColor } from '@/lib/palette'
import { cn } from '@/lib/utils'
import { useUi } from '@/stores/ui'
import { useIsMobile } from '@/composables/useBreakpoints'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const ui = useUi()
const isMobile = useIsMobile()
const look = useDocLookups()

const input = ref<HTMLInputElement>()
const text = ref(typeof route.query.q === 'string' ? route.query.q : '')
const committed = ref(text.value)
const recent = useLocalStorage<string[]>('crate:recent-searches', [])
const facetsOpen = ref(false)

watch(
  () => route.query.q,
  (q) => {
    const v = typeof q === 'string' ? q : ''
    if (v !== committed.value) {
      text.value = v
      committed.value = v
    }
  },
)

watchDebounced(
  text,
  (v) => {
    committed.value = v.trim()
    void router.replace({ query: committed.value ? { q: committed.value } : {} })
  },
  { debounce: 250 },
)

watchDebounced(
  committed,
  (q) => {
    if (q.length < 2) return
    recent.value = [q, ...recent.value.filter((r) => r !== q)].slice(0, 6)
  },
  { debounce: 1500 },
)

onMounted(() => input.value?.focus())
watch(
  () => ui.searchFocusRequest,
  () => input.value?.focus(),
)

const search = useSearch(() => ({ q: committed.value, limit: 50 }))
const hits = computed(() => search.data.value?.items ?? [])
const parsed = computed(() => parseQuery(committed.value))

function setQuery(q: string) {
  text.value = q
  committed.value = q.trim()
  void router.replace({ query: committed.value ? { q: committed.value } : {} })
}

// --- hints & autocomplete --------------------------------------------------
const HINTS: { key: FilterKey | 'phrase'; label: string; example: string }[] = [
  { key: 'tag', label: 'search.hintTag', example: 'tag:' },
  { key: 'from', label: 'search.hintFrom', example: 'from:' },
  { key: 'type', label: 'search.hintType', example: 'type:' },
  { key: 'folder', label: 'search.hintFolder', example: 'folder:' },
  { key: 'after', label: 'search.hintAfter', example: 'after:2025' },
  { key: 'before', label: 'search.hintBefore', example: 'before:2026-06' },
  { key: 'phrase', label: 'search.hintPhrase', example: '"…"' },
]

async function insertHint(h: (typeof HINTS)[number]) {
  const base = text.value.trimEnd()
  const token = h.key === 'phrase' ? '""' : h.example
  text.value = base ? `${base} ${token}` : token
  await nextTick()
  const el = input.value
  if (!el) return
  el.focus()
  const pos = h.key === 'phrase' ? text.value.length - 1 : text.value.length
  el.setSelectionRange(pos, pos)
  cursor.value = pos
}

const cursor = ref(0)
const suggestIndex = ref(0)
const prefix = computed(() => activeFilterPrefix(text.value, cursor.value))

const suggestions = computed(() => {
  const p = prefix.value
  if (!p) return []
  const l = look.lookups.value
  const pool =
    p.key === 'tag'
      ? l.tags.list.map((x) => ({ label: x.name, color: safeColor(x.color) }))
      : p.key === 'from'
        ? l.correspondents.list.map((x) => ({ label: x.name, color: undefined }))
        : p.key === 'type'
          ? l.documentTypes.list.map((x) => ({ label: x.name, color: undefined }))
          : p.key === 'folder'
            ? l.folders.list.map((x) => ({ label: x.name, color: undefined }))
            : []
  const q = p.partial.toLowerCase()
  return pool.filter((x) => x.label.toLowerCase().includes(q)).slice(0, 8)
})
watch(suggestions, () => (suggestIndex.value = 0))

function trackCursor() {
  cursor.value = input.value?.selectionStart ?? text.value.length
}

async function applySuggestion(label: string) {
  const p = prefix.value
  if (!p) return
  const before = text.value.slice(0, cursor.value)
  const after = text.value.slice(cursor.value).replace(/^[^\s]*/, '')
  const replaced = before.replace(/(-?[a-zA-Z]+:)"?[^"\s]*$/, (_m, k: string) => `${k}${/\s/.test(label) ? `"${label}"` : label}`)
  text.value = `${replaced} ${after.trimStart()}`.replace(/\s+$/, ' ')
  await nextTick()
  const pos = replaced.length + 1
  input.value?.setSelectionRange(pos, pos)
  cursor.value = pos
}

function onKeydown(e: KeyboardEvent) {
  const n = suggestions.value.length
  if (!n) return
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    suggestIndex.value = (suggestIndex.value + 1) % n
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    suggestIndex.value = (suggestIndex.value - 1 + n) % n
  } else if (e.key === 'Enter' || e.key === 'Tab') {
    e.preventDefault()
    void applySuggestion(suggestions.value[suggestIndex.value]!.label)
  } else if (e.key === 'Escape') {
    cursor.value = -1
  }
}

// --- facets ------------------------------------------------------------------
function countBy(keys: (string | null | undefined)[]) {
  const m = new Map<string, number>()
  for (const k of keys) if (k) m.set(k, (m.get(k) ?? 0) + 1)
  return m
}

const facets = computed(() => {
  const l = look.lookups.value
  const docs = hits.value.map((h) => h.document)
  const q = committed.value
  const build = (key: FilterKey, counts: Map<string, number>, resolve: (id: string) => { name: string; color?: string } | undefined) =>
    [...counts.entries()]
      .map(([id, count]): Facet | null => {
        const item = resolve(id)
        return item ? { value: item.name, label: item.name, color: item.color, count, active: hasFilter(q, key, item.name) } : null
      })
      .filter((f): f is Facet => !!f)
      .sort((a, b) => Number(b.active) - Number(a.active) || b.count - a.count)
  return {
    tag: build('tag', countBy(docs.flatMap((d) => d.tagIds)), (id) => {
      const x = l.tags.byId.get(id)
      return x && { name: x.name, color: safeColor(x.color) }
    }),
    from: build('from', countBy(docs.map((d) => d.correspondentId)), (id) => l.correspondents.byId.get(id)),
    type: build('type', countBy(docs.map((d) => d.documentTypeId)), (id) => l.documentTypes.byId.get(id)),
    folder: build('folder', countBy(docs.map((d) => d.folderId)), (id) => l.folders.byId.get(id)),
  }
})
const hasFacets = computed(() => Object.values(facets.value).some((f) => f.length))

function toggleFacet(key: FilterKey, value: string) {
  setQuery(toggleFilter(committed.value, key, value))
}
</script>

<template>
  <div class="mx-auto w-full max-w-6xl px-4 py-5 md:px-8 md:py-8">
    <h1 class="sr-only">{{ t('search.title') }}</h1>
    <form role="search" class="relative" @submit.prevent="setQuery(text)">
      <Search class="pointer-events-none absolute top-1/2 left-4 size-5 -translate-y-1/2 text-muted-foreground" />
      <input
        ref="input"
        v-model="text"
        type="search"
        role="combobox"
        :aria-expanded="suggestions.length > 0"
        aria-controls="search-suggestions"
        aria-autocomplete="list"
        :aria-label="t('search.label')"
        :placeholder="t('search.placeholder')"
        autocomplete="off"
        spellcheck="false"
        class="h-13 w-full rounded-xl border border-input bg-background pr-12 pl-12 text-base shadow-sm outline-none transition-[border-color,box-shadow] placeholder:text-subtle-foreground focus:border-ring focus:ring-4 focus:ring-ring/15 md:h-14 md:text-[17px]"
        @input="trackCursor"
        @click="trackCursor"
        @keyup="trackCursor"
        @keydown="onKeydown"
        @blur="cursor = -1"
        @focus="trackCursor"
      />
      <Spinner v-if="search.isFetching.value" class="absolute top-1/2 right-12 size-4 -translate-y-1/2 text-muted-foreground" />
      <button
        v-if="text"
        type="button"
        class="absolute top-1/2 right-3 inline-flex size-8 -translate-y-1/2 items-center justify-center rounded-md text-muted-foreground hover:bg-hover hover:text-foreground"
        :aria-label="t('common.clear')"
        @click="setQuery(''), input?.focus()"
      >
        <X class="size-4" />
      </button>
      <ul
        v-if="suggestions.length"
        id="search-suggestions"
        role="listbox"
        class="absolute inset-x-0 top-full z-20 mt-1.5 max-h-72 overflow-y-auto rounded-lg border border-border bg-popover p-1 shadow-lg"
      >
        <li
          v-for="(s, i) in suggestions"
          :key="s.label"
          role="option"
          :aria-selected="i === suggestIndex"
          :class="cn('flex h-9 cursor-default items-center gap-2 rounded-md px-2.5 text-sm', i === suggestIndex && 'bg-hover')"
          @mousedown.prevent="applySuggestion(s.label)"
          @mousemove="suggestIndex = i"
        >
          <span class="font-mono text-xs text-subtle-foreground">{{ prefix?.key }}:</span>
          <span v-if="s.color" class="size-2 rounded-full" :style="{ background: s.color }" />
          {{ s.label }}
        </li>
      </ul>
    </form>

    <div class="mt-3 flex flex-wrap items-center gap-1.5">
      <span class="mr-1 text-xs text-muted-foreground">{{ t('search.hintsTitle') }}</span>
      <button
        v-for="h in HINTS"
        :key="h.key"
        type="button"
        class="inline-flex h-7 items-center gap-1.5 rounded-md border border-border bg-background px-2 text-xs transition-colors hover:bg-hover pointer-coarse:h-9"
        @click="insertHint(h)"
      >
        <code class="font-mono text-[11px] text-primary-text">{{ h.example }}</code>
        <span class="text-muted-foreground">{{ t(h.label) }}</span>
      </button>
    </div>

    <div v-if="parsed.filters.length" class="mt-4 flex flex-wrap items-center gap-1.5" :aria-label="t('search.activeFilters')">
      <span
        v-for="f in parsed.filters"
        :key="formatFilter(f)"
        class="inline-flex h-7 items-center gap-1 rounded-md bg-primary-soft pr-1 pl-2 font-mono text-xs text-primary-text"
      >
        {{ formatFilter(f) }}
        <button
          type="button"
          class="inline-flex size-5 items-center justify-center rounded hover:bg-primary-soft-strong"
          :aria-label="t('search.removeFilter', { filter: formatFilter(f) })"
          @click="setQuery(removeFilter(committed, f.key, f.value))"
        >
          <X class="size-3" />
        </button>
      </span>
    </div>

    <!-- start state -->
    <div v-if="!committed" class="mt-10">
      <EmptyState :icon="Search" :title="t('search.startTitle')" :description="t('search.startBody')" />
      <div v-if="recent.length" class="mx-auto max-w-md">
        <div class="mb-1 flex items-center justify-between px-2">
          <h2 class="text-xs font-medium text-muted-foreground">{{ t('search.recent') }}</h2>
          <button type="button" class="text-xs text-muted-foreground hover:text-foreground" @click="recent = []">
            {{ t('search.clearRecent') }}
          </button>
        </div>
        <ul>
          <li v-for="r in recent" :key="r">
            <button type="button" class="flex h-9 w-full items-center gap-2.5 rounded-md px-2 text-left text-sm hover:bg-hover" @click="setQuery(r)">
              <History class="size-4 text-muted-foreground" /> <span class="truncate">{{ r }}</span>
            </button>
          </li>
        </ul>
      </div>
    </div>

    <div v-else class="mt-6 grid gap-8 md:grid-cols-[13rem_minmax(0,1fr)]">
      <aside v-if="!isMobile" class="flex flex-col gap-5" :aria-label="t('search.facets')">
        <template v-if="hasFacets">
          <FacetList :title="t('search.facetTags')" :facets="facets.tag" @toggle="toggleFacet('tag', $event)" />
          <FacetList :title="t('search.facetFrom')" :facets="facets.from" @toggle="toggleFacet('from', $event)" />
          <FacetList :title="t('search.facetKind')" :facets="facets.type" @toggle="toggleFacet('type', $event)" />
          <FacetList :title="t('search.facetFolder')" :facets="facets.folder" @toggle="toggleFacet('folder', $event)" />
        </template>
      </aside>

      <section aria-live="polite" class="min-w-0">
        <div class="mb-3 flex items-center justify-between">
          <p class="text-sm text-muted-foreground tabular">
            <template v-if="search.data.value">{{ t('search.results', { count: search.data.value.total }, search.data.value.total) }}</template>
          </p>
          <Button v-if="isMobile && hasFacets" variant="outline" size="sm" @click="facetsOpen = true">
            <SlidersHorizontal /> {{ t('search.facets') }}
          </Button>
        </div>

        <ul v-if="search.isPending.value && !search.data.value" class="flex flex-col gap-2">
          <li v-for="i in 5" :key="i" class="flex gap-4 rounded-lg p-3">
            <Skeleton class="h-20 w-15 shrink-0" />
            <div class="flex-1 space-y-2 pt-1">
              <Skeleton class="h-4 w-1/2" />
              <Skeleton class="h-3 w-1/3" />
              <Skeleton class="h-3 w-full" />
            </div>
          </li>
        </ul>

        <EmptyState
          v-else-if="!hits.length"
          :icon="SearchX"
          :title="t('search.emptyTitle')"
          :description="t('search.emptyBody')"
        />

        <ul v-else class="flex flex-col" :class="search.isPlaceholderData.value && 'opacity-60 transition-opacity'">
          <li v-for="hit in hits" :key="hit.document.id">
            <RouterLink
              :to="`/documents/${hit.document.id}`"
              class="group flex gap-4 rounded-lg p-3 outline-none transition-colors hover:bg-hover/60 focus-visible:ring-2 focus-visible:ring-ring"
            >
              <DocumentThumb :doc="hit.document" class="h-20 w-15 shrink-0 rounded-md border border-border" />
              <div class="min-w-0 flex-1">
                <div class="truncate text-[15px] font-medium group-hover:underline">{{ hit.document.title }}</div>
                <div class="mt-0.5 flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
                  <span v-if="look.correspondent(hit.document)">{{ look.correspondent(hit.document) }}</span>
                  <span v-if="look.documentType(hit.document)" aria-hidden="true">·</span>
                  <span v-if="look.documentType(hit.document)">{{ look.documentType(hit.document) }}</span>
                  <span aria-hidden="true">·</span>
                  <span class="tabular">{{ formatDate(hit.document.documentDate ?? hit.document.createdAt, locale) }}</span>
                  <template v-if="look.folder(hit.document)">
                    <span aria-hidden="true">·</span><span>{{ look.folder(hit.document) }}</span>
                  </template>
                </div>
                <p v-if="hit.snippet" class="mt-1.5 line-clamp-2 text-[13px] leading-relaxed text-foreground/80">
                  <Snippet :snippet="hit.snippet" />
                </p>
                <div v-if="hit.document.tagIds.length" class="mt-2 flex flex-wrap gap-1">
                  <TagPill v-for="tag in look.card(hit.document).tags" :key="tag.id" :name="tag.name" :color="tag.color" />
                </div>
              </div>
            </RouterLink>
          </li>
        </ul>
      </section>
    </div>

    <Dialog v-model:open="facetsOpen" :title="t('search.facets')">
      <div class="flex flex-col gap-5 pb-4">
        <FacetList :title="t('search.facetTags')" :facets="facets.tag" @toggle="toggleFacet('tag', $event)" />
        <FacetList :title="t('search.facetFrom')" :facets="facets.from" @toggle="toggleFacet('from', $event)" />
        <FacetList :title="t('search.facetKind')" :facets="facets.type" @toggle="toggleFacet('type', $event)" />
        <FacetList :title="t('search.facetFolder')" :facets="facets.folder" @toggle="toggleFacet('folder', $event)" />
      </div>
    </Dialog>
  </div>
</template>
