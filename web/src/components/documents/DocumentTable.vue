<script setup lang="ts">
import { DropdownMenuCheckboxItem, DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import { useVirtualizer } from '@tanstack/vue-virtual'
import { ArrowDown, ArrowUp, Check, Columns3 } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { Document, DocumentSort, ID } from '@/api'
import Checkbox from '@/components/ui/Checkbox.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Spinner from '@/components/ui/Spinner.vue'
import DropdownMenuContent from '@/components/ui/DropdownMenuContent.vue'
import { menuItemClass, menuLabelClass } from '@/components/ui/menu-styles'
import DocumentThumb from './DocumentThumb.vue'
import TagPill from './TagPill.vue'
import EntityChips from './EntityChips.vue'
import { docEntityIds } from '@/lib/entities'
import StatusBadge from './StatusBadge.vue'
import ContextMenu from './ContextMenu.vue'
import { useDocLookups } from './useDocLookups'
import type { Selection } from '@/composables/useSelection'
import { useDocumentMenu } from '@/composables/useDocumentMenu'
import { TABLE_COLUMNS, usePreferences, type TableColumn } from '@/stores/preferences'
import { formatBytes, formatDate } from '@/lib/format'
import { formatFieldValue } from '@/lib/field-query'
import { useFields } from '@/queries'
import { startDocumentDrag } from '@/lib/dnd'
import { cn } from '@/lib/utils'

const props = defineProps<{
  docs: Document[]
  selection: Selection
  loading?: boolean
  hasMore?: boolean
  loadingMore?: boolean
  hideFolderColumn?: boolean
}>()
const sort = defineModel<DocumentSort>('sort', { required: true })
const emit = defineEmits<{ loadMore: [] }>()

const { t, locale } = useI18n()
const router = useRouter()
const prefs = usePreferences()
const look = useDocLookups()
const { actionsFor } = useDocumentMenu()

const ROW = 44
const scrollEl = ref<HTMLElement>()

const columns = computed(() =>
  TABLE_COLUMNS.filter((c) => prefs.tableColumns.includes(c) && !(c === 'folder' && props.hideFolderColumn)),
)

const WIDTHS: Record<TableColumn, string> = {
  from: 'minmax(120px, 1.1fr)',
  kind: 'minmax(100px, 0.9fr)',
  tags: 'minmax(140px, 1.3fr)',
  entities: 'minmax(120px, 1fr)',
  folder: 'minmax(120px, 1fr)',
  documentDate: '118px',
  createdAt: '118px',
  size: '84px',
  pages: '64px',
  asn: '72px',
  status: '116px',
}
const LABELS: Record<TableColumn, string> = {
  from: 'terms.from',
  kind: 'terms.kind',
  tags: 'terms.tags',
  entities: 'terms.entities',
  folder: 'terms.folder',
  documentDate: 'terms.date',
  createdAt: 'terms.added',
  size: 'terms.size',
  pages: 'terms.pages',
  asn: 'terms.asn',
  status: 'terms.status',
}
const SORTABLE: Partial<Record<TableColumn | 'title', 'title' | 'documentDate' | 'createdAt'>> = {
  title: 'title',
  documentDate: 'documentDate',
  createdAt: 'createdAt',
}

const fieldDefs = useFields()
const fieldCols = computed(() => {
  const wanted = new Set(prefs.fieldColumns)
  return (fieldDefs.data.value ?? []).filter((f) => wanted.has(f.key))
})
const gridTemplate = computed(() =>
  ['40px', 'minmax(240px, 3fr)', ...columns.value.map((c) => WIDTHS[c]), ...fieldCols.value.map(() => 'minmax(120px, 1fr)')].join(' '),
)
const minWidth = computed(() => 280 + columns.value.length * 120 + fieldCols.value.length * 120)

const virtualizer = useVirtualizer(
  computed(() => ({
    count: props.docs.length,
    getScrollElement: () => scrollEl.value ?? null,
    estimateSize: () => ROW,
    overscan: 12,
  })),
)
const virtualRows = computed(() => virtualizer.value.getVirtualItems())
const totalSize = computed(() => virtualizer.value.getTotalSize())

watch(virtualRows, (rows) => {
  const last = rows[rows.length - 1]
  if (last && last.index >= props.docs.length - 15 && props.hasMore && !props.loadingMore) emit('loadMore')
})

function sortState(col: 'title' | 'documentDate' | 'createdAt') {
  if (sort.value === col) return 'ascending'
  if (sort.value === `-${col}`) return 'descending'
  return 'none'
}

function toggleSort(col: 'title' | 'documentDate' | 'createdAt') {
  const state = sortState(col)
  // titles start A–Z, dates start newest first
  if (state === 'none') sort.value = (col === 'title' ? col : `-${col}`) as DocumentSort
  else sort.value = (state === 'ascending' ? `-${col}` : col) as DocumentSort
}

function toggleColumn(col: TableColumn, on: boolean) {
  const set = new Set(prefs.tableColumns)
  if (on) set.add(col)
  else set.delete(col)
  prefs.tableColumns = TABLE_COLUMNS.filter((c) => set.has(c))
}

function toggleField(key: string, on: boolean) {
  const set = new Set(prefs.fieldColumns)
  if (on) set.add(key)
  else set.delete(key)
  prefs.fieldColumns = [...set]
}

function fieldText(doc: Document, id: string) {
  const value = doc.fields?.[id]
  if (typeof value === 'boolean') return value ? t('common.yes') : t('common.no')
  return formatFieldValue(value, locale.value)
}

function onRowClick(doc: Document, e: MouseEvent) {
  if (props.selection.click(doc.id, e)) return
  void router.push(`/documents/${doc.id}`)
}

const menuIds = ref<ID[]>([])
const menuItems = computed(() => (menuIds.value.length ? actionsFor(menuIds.value, { onDone: () => props.selection.clear(), selection: props.selection }) : []))

function onContext(doc: Document) {
  props.selection.focusFor(doc.id)
  menuIds.value = props.selection.ids.value.length ? props.selection.ids.value : [doc.id]
}

function onDragStart(doc: Document, e: DragEvent) {
  const ids = props.selection.isSelected(doc.id) ? props.selection.ids.value : [doc.id]
  startDocumentDrag(e, ids, doc.title)
}

const headerChecked = computed<boolean | 'indeterminate'>({
  get: () => (props.selection.allSelected.value ? true : props.selection.someSelected.value ? 'indeterminate' : false),
  set: (v) => (v === true ? props.selection.selectAll() : props.selection.clear()),
})
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <ContextMenu :items="menuItems">
      <div ref="scrollEl" class="relative min-h-0 flex-1 overflow-auto scrollbar-thin">
        <div role="table" :aria-rowcount="docs.length + 1" :style="{ minWidth: `${minWidth}px` }">
          <div
            role="row"
            class="sticky top-0 z-10 grid h-9 items-center border-b border-border bg-background/95 text-xs font-medium text-muted-foreground backdrop-blur"
            :style="{ gridTemplateColumns: gridTemplate }"
          >
            <div role="columnheader" class="flex justify-center">
              <Checkbox v-model="headerChecked" :aria-label="t('common.selectAll')" />
            </div>
            <div role="columnheader" :aria-sort="sortState('title')" class="px-2">
              <button type="button" class="inline-flex items-center gap-1 rounded hover:text-foreground" @click="toggleSort('title')">
                {{ t('table.title') }}
                <ArrowUp v-if="sortState('title') === 'ascending'" class="size-3" />
                <ArrowDown v-else-if="sortState('title') === 'descending'" class="size-3" />
              </button>
            </div>
            <div
              v-for="col in columns"
              :key="col"
              role="columnheader"
              :aria-sort="SORTABLE[col] ? sortState(SORTABLE[col]!) : undefined"
              class="truncate px-2"
            >
              <button
                v-if="SORTABLE[col]"
                type="button"
                class="inline-flex items-center gap-1 rounded hover:text-foreground"
                @click="toggleSort(SORTABLE[col]!)"
              >
                {{ t(LABELS[col]) }}
                <ArrowUp v-if="sortState(SORTABLE[col]!) === 'ascending'" class="size-3" />
                <ArrowDown v-else-if="sortState(SORTABLE[col]!) === 'descending'" class="size-3" />
              </button>
              <span v-else>{{ t(LABELS[col]) }}</span>
            </div>
            <div v-for="field in fieldCols" :key="field.id" role="columnheader" class="truncate px-2">{{ field.name }}</div>
            <div class="absolute top-1 right-2">
              <DropdownMenuRoot>
                <DropdownMenuTrigger
                  class="inline-flex size-7 items-center justify-center rounded-md bg-background text-muted-foreground hover:bg-hover hover:text-foreground"
                  :aria-label="t('browse.columns')"
                >
                  <Columns3 class="size-4" />
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <div :class="menuLabelClass">{{ t('browse.columns') }}</div>
                  <DropdownMenuCheckboxItem
                    v-for="col in TABLE_COLUMNS"
                    :key="col"
                    :model-value="prefs.tableColumns.includes(col)"
                    :class="menuItemClass"
                    @update:model-value="toggleColumn(col, !!$event)"
                    @select.prevent
                  >
                    <span class="flex-1">{{ t(LABELS[col]) }}</span>
                    <Check v-if="prefs.tableColumns.includes(col)" class="text-primary-text!" />
                  </DropdownMenuCheckboxItem>
                  <DropdownMenuCheckboxItem
                    v-for="field in fieldDefs.data.value ?? []"
                    :key="field.id"
                    :model-value="prefs.fieldColumns.includes(field.key)"
                    :class="menuItemClass"
                    @update:model-value="toggleField(field.key, !!$event)"
                    @select.prevent
                  >
                    <span class="flex-1">{{ field.name }}</span>
                    <Check v-if="prefs.fieldColumns.includes(field.key)" class="text-primary-text!" />
                  </DropdownMenuCheckboxItem>
                </DropdownMenuContent>
              </DropdownMenuRoot>
            </div>
          </div>

          <div v-if="loading" class="divide-y divide-border">
            <div v-for="i in 10" :key="i" class="grid h-11 items-center gap-2 px-3" :style="{ gridTemplateColumns: gridTemplate }">
              <Skeleton class="mx-auto size-4" />
              <div class="flex items-center gap-2"><Skeleton class="h-8 w-6" /><Skeleton class="h-3.5 w-2/3" /></div>
              <Skeleton v-for="c in columns" :key="c" class="h-3 w-3/4" />
            </div>
          </div>

          <div v-else :style="{ height: `${totalSize}px` }" class="relative">
            <div
              v-for="vr in virtualRows"
              :key="docs[vr.index]!.id"
              role="row"
              :aria-rowindex="vr.index + 2"
              :aria-selected="selection.isSelected(docs[vr.index]!.id)"
              :data-id="docs[vr.index]!.id"
              draggable="true"
              :class="
                cn(
                  'absolute inset-x-0 grid cursor-default items-center border-b border-border text-[13px] transition-colors',
                  selection.isSelected(docs[vr.index]!.id) ? 'bg-primary-soft' : 'hover:bg-hover/60',
                  docs[vr.index]!.supersededBy && 'opacity-60',
                )
              "
              :style="{ height: `${ROW}px`, transform: `translateY(${vr.start}px)`, gridTemplateColumns: gridTemplate }"
              @click="onRowClick(docs[vr.index]!, $event)"
              @contextmenu="onContext(docs[vr.index]!)"
              @dragstart="onDragStart(docs[vr.index]!, $event)"
            >
              <div role="cell" class="flex justify-center" @click.stop>
                <Checkbox
                  :model-value="selection.isSelected(docs[vr.index]!.id)"
                  :aria-label="t('table.selectRow', { title: docs[vr.index]!.title })"
                  @update:model-value="selection.toggle(docs[vr.index]!.id)"
                />
              </div>
              <div role="cell" class="flex min-w-0 items-center gap-2.5 px-2">
                <DocumentThumb :doc="docs[vr.index]!" class="h-8 w-6 shrink-0 rounded-sm border border-border" />
                <a
                  :href="router.resolve(`/documents/${docs[vr.index]!.id}`).href"
                  class="truncate font-medium outline-none hover:underline focus-visible:underline"
                  @click.prevent
                  @keydown.enter.prevent="router.push(`/documents/${docs[vr.index]!.id}`)"
                  >{{ docs[vr.index]!.title || docs[vr.index]!.originalFilename }}</a
                >
                <StatusBadge :status="docs[vr.index]!.status" hide-ready />
                <span v-if="docs[vr.index]!.supersededBy" class="shrink-0 text-[11px] text-muted-foreground">{{ t('document.superseded') }}</span>
              </div>
              <div v-for="col in columns" :key="col" role="cell" class="min-w-0 truncate px-2 text-muted-foreground">
                <template v-if="col === 'from'">{{ look.correspondent(docs[vr.index]!) }}</template>
                <template v-else-if="col === 'kind'">{{ look.documentType(docs[vr.index]!) }}</template>
                <div v-else-if="col === 'tags'" class="flex min-w-0 gap-1 overflow-hidden">
                  <TagPill
                    v-for="tag in look.card(docs[vr.index]!).tags?.slice(0, 3)"
                    :key="tag.id"
                    :name="tag.name"
                    :color="tag.color"
                  />
                </div>
                <EntityChips v-else-if="col === 'entities'" :ids="docEntityIds(docs[vr.index]!)" :max="2" class="flex-nowrap overflow-hidden" />
                <template v-else-if="col === 'folder'">{{ look.folder(docs[vr.index]!) }}</template>
                <span v-else-if="col === 'documentDate'" class="tabular">{{
                  formatDate(docs[vr.index]!.documentDate, locale)
                }}</span>
                <span v-else-if="col === 'createdAt'" class="tabular">{{ formatDate(docs[vr.index]!.createdAt, locale) }}</span>
                <span v-else-if="col === 'size'" class="tabular">{{ formatBytes(docs[vr.index]!.size, locale) }}</span>
                <span v-else-if="col === 'pages'" class="tabular">{{ docs[vr.index]!.pageCount ?? '' }}</span>
                <span v-else-if="col === 'asn'" class="font-mono text-xs">{{ docs[vr.index]!.asn ?? '' }}</span>
                <StatusBadge v-else-if="col === 'status'" :status="docs[vr.index]!.status" />
              </div>
              <div v-for="field in fieldCols" :key="field.id" role="cell" class="min-w-0 truncate px-2 text-muted-foreground">
                {{ fieldText(docs[vr.index]!, field.id) }}
              </div>
            </div>
          </div>
          <div v-if="loadingMore" class="flex items-center justify-center gap-2 py-4 text-xs text-muted-foreground">
            <Spinner /> {{ t('browse.loadingMore') }}
          </div>
        </div>
      </div>
    </ContextMenu>
  </div>
</template>
