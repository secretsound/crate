<script setup lang="ts">
import { useVirtualizer } from '@tanstack/vue-virtual'
import { Check, GalleryVerticalEnd } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { Document } from '@/api'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Spinner from '@/components/ui/Spinner.vue'
import ContextMenu from './ContextMenu.vue'
import DocumentThumb from './DocumentThumb.vue'
import type { Selection } from '@/composables/useSelection'
import { useDocumentMenu } from '@/composables/useDocumentMenu'
import { useDocLookups } from './useDocLookups'
import { buildTimeline, timelineDay, type TimelineMark } from '@/lib/timeline'
import { formatDate } from '@/lib/format'
import { cn } from '@/lib/utils'

const props = defineProps<{
  docs: Document[]
  selection: Selection
  loading?: boolean
  hasMore?: boolean
  loadingMore?: boolean
}>()
const emit = defineEmits<{ loadMore: [] }>()

const { t, locale } = useI18n()
const router = useRouter()
const { actionsFor } = useDocumentMenu()
const look = useDocLookups()

const built = computed(() => buildTimeline(props.docs))
const rows = computed(() => built.value.rows)
const marks = computed(() => built.value.marks)

const scrollEl = ref<HTMLElement>()
const virtualizer = useVirtualizer(
  computed(() => ({
    count: rows.value.length,
    getScrollElement: () => scrollEl.value ?? null,
    estimateSize: (index: number) => {
      const row = rows.value[index]
      if (!row || row.kind === 'doc') return 72
      return row.kind === 'year' ? 44 : 32
    },
    overscan: 8,
  })),
)
const virtualRows = computed(() => virtualizer.value.getVirtualItems())

const activeKey = computed(() => {
  const first = virtualRows.value[0]?.index ?? 0
  let current: TimelineMark | undefined
  for (const mark of marks.value) {
    if (mark.index <= first) current = mark
  }
  return current?.key ?? marks.value[0]?.key
})

const scrub = computed(() => {
  const fmt = new Intl.DateTimeFormat(locale.value, { month: 'short' })
  const groups: { key: string; label: string; items: { key: string; label: string }[] }[] = []
  for (const mark of marks.value) {
    if (mark.undated) {
      groups.push({ key: 'undated', label: t('timeline.undated'), items: [{ key: mark.key, label: t('timeline.undated') }] })
      continue
    }
    const year = String(mark.year)
    let group = groups.find((item) => item.key === year)
    if (!group) {
      group = { key: year, label: year, items: [] }
      groups.push(group)
    }
    const label = mark.month === undefined ? year : fmt.format(new Date(mark.year ?? 2026, mark.month, 1))
    group.items.push({ key: mark.key, label })
  }
  return groups
})

watch(virtualRows, (items) => {
  const last = items[items.length - 1]
  if (last && last.index >= rows.value.length - 6 && props.hasMore && !props.loadingMore) emit('loadMore')
})

function jump(key: string) {
  const mark = marks.value.find((item) => item.key === key)
  if (!mark) return
  virtualizer.value.scrollToIndex(mark.index, { align: 'start' })
}

function monthLabel(year: number, month: number) {
  return new Intl.DateTimeFormat(locale.value, { month: 'long' }).format(new Date(year, month, 1))
}

function onClick(doc: Document, e: MouseEvent) {
  if (props.selection.click(doc.id, e)) return
  void router.push(`/documents/${doc.id}`)
}

const menuIds = ref<string[]>([])
const menuItems = computed(() =>
  menuIds.value.length ? actionsFor(menuIds.value, { onDone: () => props.selection.clear(), selection: props.selection }) : [],
)
function onContext(doc: Document) {
  props.selection.focusFor(doc.id)
  menuIds.value = props.selection.ids.value.length ? props.selection.ids.value : [doc.id]
}
</script>

<template>
  <div data-testid="view-timeline" class="flex h-full min-h-0">
    <nav
      v-if="marks.length"
      class="hidden w-20 shrink-0 flex-col gap-0.5 overflow-y-auto border-r border-border py-3 sm:flex"
      :aria-label="t('timeline.scrubber')"
    >
      <div v-for="group in scrub" :key="group.key" class="mb-1">
        <div v-if="group.key !== 'undated'" class="px-2 pt-2 text-[11px] font-medium text-muted-foreground tabular">{{ group.label }}</div>
        <button
          v-for="item in group.items"
          :key="item.key"
          type="button"
          class="flex min-h-11 w-full items-center rounded-md px-2 text-left text-xs font-medium text-muted-foreground hover:bg-hover hover:text-foreground aria-[current=true]:bg-accent aria-[current=true]:text-foreground"
          :aria-current="item.key === activeKey ? 'true' : undefined"
          :aria-label="t('timeline.jump', { label: group.key === 'undated' ? item.label : `${item.label} ${group.label}` })"
          @click="jump(item.key)"
        >
          {{ item.label }}
        </button>
      </div>
    </nav>

    <div class="flex min-w-0 flex-1 flex-col">
      <div v-if="marks.length" class="flex gap-1 overflow-x-auto border-b border-border px-3 py-2 sm:hidden">
        <button
          v-for="mark in marks"
          :key="mark.key"
          type="button"
          class="flex h-11 shrink-0 items-center rounded-md px-3 text-xs font-medium text-muted-foreground aria-[current=true]:bg-accent aria-[current=true]:text-foreground"
          :aria-current="mark.key === activeKey ? 'true' : undefined"
          @click="jump(mark.key)"
        >
          {{ mark.undated ? t('timeline.undated') : mark.month === undefined ? mark.year : monthLabel(mark.year ?? 0, mark.month).slice(0, 3) }}
        </button>
      </div>

      <EmptyState v-if="!loading && !docs.length" :icon="GalleryVerticalEnd" :title="t('timeline.empty')" :description="t('timeline.emptyBody')" />
      <div v-else-if="loading && !docs.length" class="space-y-3 px-4 py-4 md:px-6">
        <Skeleton v-for="i in 6" :key="i" class="h-14 rounded-lg" />
      </div>
      <ContextMenu v-else :items="menuItems">
        <div ref="scrollEl" class="h-full overflow-y-auto px-4 pt-2 pb-24 scrollbar-thin md:px-6">
          <div class="relative w-full" :style="{ height: `${virtualizer.getTotalSize()}px` }">
            <div
              v-for="vr in virtualRows"
              :key="String(vr.key)"
              class="absolute inset-x-0"
              :style="{ transform: `translateY(${vr.start}px)` }"
            >
              <template v-if="rows[vr.index]?.kind === 'year'">
                <h2 class="pt-3 pb-1 text-sm font-semibold tracking-tight">
                  {{ rows[vr.index]?.undated ? t('timeline.undated') : rows[vr.index]?.year }}
                </h2>
              </template>
              <template v-else-if="rows[vr.index]?.kind === 'month'">
                <h3 class="pt-1 pb-1 text-xs font-medium tracking-wide text-muted-foreground uppercase">
                  {{ monthLabel(rows[vr.index]!.year ?? 0, rows[vr.index]!.month ?? 0) }}
                </h3>
              </template>
              <a
                v-else-if="rows[vr.index]?.doc"
                :href="router.resolve(`/documents/${rows[vr.index]!.doc!.id}`).href"
                :aria-label="rows[vr.index]!.doc!.title"
                :class="
                  cn(
                    'group flex min-h-16 items-center gap-3 rounded-lg border bg-card px-2 py-1.5 outline-none focus-visible:ring-2 focus-visible:ring-ring',
                    selection.isSelected(rows[vr.index]!.doc!.id) ? 'border-ring ring-2 ring-ring/30' : 'border-border hover:border-border-strong',
                  )
                "
                @click.prevent="onClick(rows[vr.index]!.doc!, $event)"
                @contextmenu="onContext(rows[vr.index]!.doc!)"
              >
                <button
                  type="button"
                  role="checkbox"
                  :aria-checked="selection.isSelected(rows[vr.index]!.doc!.id)"
                  :aria-label="t('table.selectRow', { title: rows[vr.index]!.doc!.title })"
                  :class="
                    cn(
                      'flex size-11 shrink-0 items-center justify-center rounded-md border',
                      selection.isSelected(rows[vr.index]!.doc!.id)
                        ? 'border-primary bg-primary text-primary-foreground'
                        : 'border-transparent text-transparent hover:border-border hover:bg-muted hover:text-foreground',
                    )
                  "
                  @click.stop.prevent="selection.toggle(rows[vr.index]!.doc!.id)"
                >
                  <Check class="size-4" stroke-width="3" />
                </button>
                <DocumentThumb :doc="rows[vr.index]!.doc!" class="size-11 shrink-0 rounded-md" />
                <span class="min-w-0 flex-1">
                  <span class="block truncate text-sm font-medium">{{ rows[vr.index]!.doc!.title }}</span>
                  <span class="block truncate text-xs text-muted-foreground">
                    <span class="tabular">{{ formatDate(timelineDay(rows[vr.index]!.doc!), locale) }}</span>
                    <template v-if="look.correspondent(rows[vr.index]!.doc!)">
                      · {{ look.correspondent(rows[vr.index]!.doc!) }}
                    </template>
                  </span>
                </span>
              </a>
            </div>
          </div>
          <div v-if="loadingMore" class="flex items-center justify-center gap-2 py-4 text-xs text-muted-foreground">
            <Spinner /> {{ t('browse.loadingMore') }}
          </div>
        </div>
      </ContextMenu>
    </div>
  </div>
</template>
