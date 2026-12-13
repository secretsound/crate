<script setup lang="ts">
import { Bookmark, FileText, FolderPlus, Inbox, LayoutGrid, List, SearchX, Upload, FolderX } from '@lucide/vue'
import { onKeyStroke } from '@vueuse/core'
import { computed, defineAsyncComponent, ref, watch, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import type { DocumentListParams, DocumentSort, DocumentStatus, PaperStatus } from '@/api'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import Tip from '@/components/ui/Tip.vue'
import ViewSwitcher from '@/components/documents/ViewSwitcher.vue'
import SortMenu from '@/components/documents/SortMenu.vue'
import DocumentTable from '@/components/documents/DocumentTable.vue'
import DocumentGallery from '@/components/documents/DocumentGallery.vue'
import FolderView from '@/components/documents/FolderView.vue'
import TimelineView from '@/components/documents/TimelineView.vue'
import CalendarView from '@/components/documents/CalendarView.vue'
import BoardView from '@/components/documents/BoardView.vue'
import BulkActionBar from '@/components/documents/BulkActionBar.vue'
import Breadcrumbs from '@/components/documents/Breadcrumbs.vue'
import DocumentFilterBar from '@/components/documents/DocumentFilterBar.vue'
import SaveViewDialog from '@/components/documents/SaveViewDialog.vue'
import { useDocumentList, useEntities, useFields, useFolders, useLookups } from '@/queries'
import { childFolders, folderAncestors } from '@/lib/folder-tree'
import { safeColor } from '@/lib/palette'
import { isTypingTarget } from '@/lib/utils'
import { documentOnDay } from '@/lib/calendar'
import { formatDate, formatNumber } from '@/lib/format'
import { useSelection } from '@/composables/useSelection'
import { useEntityParam, useQueryParam, useQueryParams } from '@/composables/useQueryState'
import { trashDocuments } from '@/composables/useDocumentActions'
import { usePreferences, type Layout, type ViewMode } from '@/stores/preferences'
import { useUi } from '@/stores/ui'

const GraphView = defineAsyncComponent(() => import('@/components/documents/GraphView.vue'))

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const prefs = usePreferences()
const ui = useUi()
const folders = useFolders()
const lookups = useLookups()

const location = computed(() => route.meta.location ?? 'all')
// vue-router reports an absent optional param as ''
const folderId = computed(() => (typeof route.params.folderId === 'string' && route.params.folderId ? route.params.folderId : undefined))
const locationKey = computed(() => (location.value === 'folder' ? 'folders' : location.value))
const allowFolders = computed(() => location.value === 'folder')

const VIEWS: ViewMode[] = ['folders', 'list', 'gallery', 'timeline', 'calendar', 'board', 'graph']
const viewParam = useQueryParam('view')
const view = computed<ViewMode>({
  get: () => {
    const fromUrl = viewParam.value as ViewMode | undefined
    const fallback = allowFolders.value ? 'folders' : 'list'
    let v = fromUrl && VIEWS.includes(fromUrl) ? fromUrl : prefs.viewFor(locationKey.value, fallback)
    if (v === 'folders' && !allowFolders.value) v = 'list'
    return v
  },
  set: (v) => {
    prefs.setView(locationKey.value, v)
    viewParam.value = v
  },
})

const layout = computed<Layout>({
  get: () => prefs.layoutFor(locationKey.value),
  set: (v) => prefs.setLayout(locationKey.value, v),
})

const sortParam = useQueryParam('sort')
const SORTS: DocumentSort[] = ['createdAt', '-createdAt', 'title', '-title', 'documentDate', '-documentDate']
function isSort(value: string | undefined): value is DocumentSort {
  if (!value) return false
  if (SORTS.includes(value as DocumentSort)) return true
  return /^-?field\.[a-z][a-z0-9_]*$/.test(value)
}
const sort = computed<DocumentSort>({
  get: () => (isSort(sortParam.value) ? sortParam.value : '-createdAt'),
  set: (v) => (sortParam.value = v === '-createdAt' ? undefined : v),
})

const tagParam = useQueryParam('tag')
const fromParam = useQueryParam('from')
const kindParam = useQueryParam('kind')
const entityParam = useEntityParam()
const toParam = useQueryParam('to')
const reviewParam = useQueryParam('needsReview')
const duplicatesParam = useQueryParam('duplicates')
const missingParam = useQueryParam('missingFields')
const hideParam = useQueryParam('hideSuperseded')
const folderQuery = useQueryParam('folder')
const unfiledQuery = useQueryParam('unfiled')
const fieldParams = useQueryParams('field')
const dayParam = useQueryParam('day')
const statusParam = useQueryParam('status')
const afterParam = useQueryParam('after')
const beforeParam = useQueryParam('before')
const placeParam = useQueryParam('location')
const paperParam = useQueryParam('paper')
const STATUSES: DocumentStatus[] = ['pending', 'processing', 'ready', 'failed']
const entities = useEntities()
const saveOpen = ref(false)
const fieldDefs = useFields()

const isoDate = (v: string | undefined) => (v && /^\d{4}-\d{2}-\d{2}$/.test(v) ? v : undefined)
const after = computed(() => isoDate(afterParam.value))
const before = computed(() => isoDate(beforeParam.value))

const params = computed<DocumentListParams>(() => {
  const p: DocumentListParams = { sort: sort.value }
  if (tagParam.value) p.tagId = tagParam.value
  if (fromParam.value) p.correspondentId = fromParam.value
  if (kindParam.value) p.documentTypeId = kindParam.value
  if (entityParam.value.length) p.entity = entityParam.value
  if (after.value) p.dateFrom = after.value
  if (before.value) p.dateTo = before.value
  if (toParam.value) p.toEntityId = toParam.value
  if (placeParam.value) p.location = placeParam.value
  if (['shred_ok', 'keep_original', 'unknown'].includes(paperParam.value ?? '')) p.paper = paperParam.value as PaperStatus
  if (reviewParam.value === 'true' || reviewParam.value === '1') p.needsReview = true
  if (duplicatesParam.value === 'true' || duplicatesParam.value === '1') p.duplicates = true
  if (missingParam.value === 'true' || missingParam.value === '1') p.missingFields = true
  if (hideParam.value === 'true' || hideParam.value === '1') p.hideSuperseded = true
  if (fieldParams.value.length) p.field = fieldParams.value
  if (STATUSES.includes(statusParam.value as DocumentStatus)) p.status = statusParam.value as DocumentStatus
  if (location.value === 'inbox') p.inbox = true
  if (location.value === 'folder') {
    if (folderId.value) p.folderId = folderId.value
    else p.unfiled = true
  } else if (folderQuery.value) p.folderId = folderQuery.value
  else if (unfiledQuery.value === 'true' || unfiledQuery.value === '1') p.unfiled = true
  return p
})

const savedQuery = computed(() => {
  const params = new URLSearchParams()
  if (location.value === 'folder') {
    if (folderId.value) params.set('folder', folderId.value)
    else params.set('unfiled', 'true')
  }
  for (const [key, value] of Object.entries(route.query)) {
    if (value == null) continue
    const list = Array.isArray(value) ? value : [value]
    for (const item of list) {
      if (typeof item === 'string' && item !== '') params.append(key, item)
    }
  }
  return params.toString()
})

const listParams = computed<DocumentListParams>(() => (view.value === 'timeline' ? { ...params.value, sort: '-documentDate' } : params.value))
const list = useDocumentList(listParams)
const docs = computed(() => list.data.value?.pages.flatMap((p) => p.items) ?? [])
const dateFields = computed(() =>
  (fieldDefs.data.value ?? [])
    .filter((field) => field.type === 'date')
    .map((field) => ({ id: field.id, key: field.key, name: field.name })),
)
const day = computed(() => (dayParam.value && /^\d{4}-\d{2}-\d{2}$/.test(dayParam.value) ? dayParam.value : undefined))
const shown = computed(() => (day.value ? docs.value.filter((doc) => documentOnDay(doc, day.value!, dateFields.value)) : docs.value))
const total = computed(() => list.data.value?.pages[0]?.total ?? 0)
const loading = computed(() => list.isPending.value)

const order = computed(() => shown.value.map((d) => d.id))
const selection = useSelection(order)

const chain = computed(() => folderAncestors(folders.data.value ?? [], folderId.value))
const currentFolder = computed(() => chain.value[chain.value.length - 1])
const subfolders = computed(() => (location.value === 'folder' ? childFolders(folders.data.value ?? [], folderId.value ?? null) : []))
const folderMissing = computed(() => !!folderId.value && folders.isSuccess.value && !currentFolder.value)

watchEffect(() => {
  ui.currentFolderId = location.value === 'folder' ? (folderId.value ?? null) : null
})
watch(
  () => route.fullPath,
  () => selection.clear(),
)

const activeFilters = computed(() => {
  const l = lookups.value
  const out: { key: string; label: string; color?: string; clear: () => void }[] = []
  if (tagParam.value) {
    const tag = l.tags.byId.get(tagParam.value)
    out.push({ key: 'tag', label: tag?.name ?? '…', color: safeColor(tag?.color), clear: () => (tagParam.value = undefined) })
  }
  if (fromParam.value)
    out.push({ key: 'from', label: `${t('terms.from')}: ${l.correspondents.byId.get(fromParam.value)?.name ?? '…'}`, clear: () => (fromParam.value = undefined) })
  if (kindParam.value)
    out.push({ key: 'kind', label: `${t('terms.kind')}: ${l.documentTypes.byId.get(kindParam.value)?.name ?? '…'}`, clear: () => (kindParam.value = undefined) })
  for (const id of entityParam.value) {
    const name = (entities.data.value ?? []).find((e) => e.id === id)?.name ?? '…'
    out.push({ key: `entity:${id}`, label: `${t('filters.entity')}: ${name}`, clear: () => (entityParam.value = entityParam.value.filter((x) => x !== id)) })
  }
  if (STATUSES.includes(statusParam.value as DocumentStatus))
    out.push({ key: 'status', label: `${t('filters.status')}: ${t(`status.${statusParam.value}`)}`, clear: () => (statusParam.value = undefined) })
  if (reviewParam.value === 'true' || reviewParam.value === '1')
    out.push({ key: 'needsReview', label: t('filters.needsReview'), clear: () => (reviewParam.value = undefined) })
  if (after.value || before.value) {
    const label =
      after.value && before.value
        ? t('filters.between', { from: formatDate(after.value, locale.value), to: formatDate(before.value, locale.value) })
        : after.value
          ? t('filters.after', { date: formatDate(after.value, locale.value) })
          : t('filters.before', { date: formatDate(before.value!, locale.value) })
    out.push({ key: 'dateRange', label, clear: () => ((afterParam.value = undefined), (beforeParam.value = undefined)) })
  }
  if (placeParam.value) out.push({ key: 'location', label: `${t('capture.location.label')}: ${placeParam.value}`, clear: () => (placeParam.value = undefined) })
  if (paperParam.value && ['shred_ok', 'keep_original', 'unknown'].includes(paperParam.value))
    out.push({ key: 'paper', label: t(`capture.paper.${paperParam.value}`), clear: () => (paperParam.value = undefined) })
  if (toParam.value) {
    const name = (entities.data.value ?? []).find((e) => e.id === toParam.value)?.name ?? '…'
    out.push({ key: 'to', label: `${t('terms.to')}: ${name}`, clear: () => (toParam.value = undefined) })
  }
  if (location.value !== 'folder' && folderQuery.value) {
    const name = (folders.data.value ?? []).find((f) => f.id === folderQuery.value)?.name ?? '…'
    out.push({ key: 'folder', label: `${t('terms.folder')}: ${name}`, clear: () => (folderQuery.value = undefined) })
  }
  if (location.value !== 'folder' && (unfiledQuery.value === 'true' || unfiledQuery.value === '1')) {
    out.push({ key: 'unfiled', label: t('browse.unfiled'), clear: () => (unfiledQuery.value = undefined) })
  }
  for (const raw of fieldParams.value) {
    out.push({ key: raw, label: raw, clear: () => (fieldParams.value = fieldParams.value.filter((item) => item !== raw)) })
  }
  if (day.value) out.push({ key: 'day', label: t('browse.onDay', { date: formatDate(day.value, locale.value) }), clear: () => (dayParam.value = undefined) })
  return out
})

const title = computed(() => {
  if (location.value === 'inbox') return t('browse.inboxTitle')
  if (location.value === 'folder') return currentFolder.value?.name ?? t('browse.foldersTitle')
  return t('browse.allTitle')
})

const emptyState = computed(() => {
  if (activeFilters.value.length) return { icon: SearchX, title: t('browse.emptyFilteredTitle'), body: t('browse.emptyFilteredBody') }
  if (location.value === 'inbox') return { icon: Inbox, title: t('browse.emptyInboxTitle'), body: t('browse.emptyInboxBody') }
  if (location.value === 'folder' && folderId.value)
    return { icon: FolderPlus, title: t('browse.emptyFolderTitle'), body: t('browse.emptyFolderBody') }
  return { icon: FileText, title: t('browse.emptyAllTitle'), body: t('browse.emptyAllBody') }
})

const FILTER_KEYS = [
  'tag',
  'from',
  'kind',
  'entity',
  'person',
  'to',
  'needsReview',
  'duplicates',
  'missingFields',
  'hideSuperseded',
  'folder',
  'unfiled',
  'field',
  'day',
  'status',
  'after',
  'before',
  'location',
  'paper',
]

// One replace: sequential param setters would each start from the stale route.query.
function clearFilters() {
  const query = { ...route.query }
  for (const key of FILTER_KEYS) delete query[key]
  void router.replace({ query })
}

function loadMore() {
  if (list.hasNextPage.value && !list.isFetchingNextPage.value) void list.fetchNextPage()
}

const layoutOptions = computed(() => [
  { value: 'grid' as const, label: t('browse.layoutGrid'), icon: LayoutGrid },
  { value: 'list' as const, label: t('browse.layoutList'), icon: List },
])

// keyboard: select all / clear / delete
onKeyStroke(['a', 'A'], (e) => {
  if (!(e.ctrlKey || e.metaKey) || isTypingTarget(e.target)) return
  e.preventDefault()
  selection.selectAll()
})
onKeyStroke('Escape', (e) => {
  if (isTypingTarget(e.target) || !selection.count.value) return
  if (document.querySelector('[role="dialog"][data-state="open"], [role="menu"][data-state="open"]')) return
  selection.clear()
})
onKeyStroke(['Delete', 'Backspace'], (e) => {
  if (isTypingTarget(e.target) || !selection.count.value) return
  if (document.querySelector('[role="dialog"][data-state="open"]')) return
  e.preventDefault()
  void trashDocuments(selection.ids.value)
  selection.clear()
})

const showEmpty = computed(
  () => !loading.value && !shown.value.length && !(view.value === 'folders' && subfolders.value.length),
)
const fillHeight = computed(() => {
  if (view.value === 'timeline' || view.value === 'calendar' || view.value === 'board' || view.value === 'graph') return true
  return (view.value === 'list' || view.value === 'gallery') && !showEmpty.value
})

const graphRestrict = computed<string[] | null>(() => {
  const narrowed =
    activeFilters.value.some((filter) => filter.key !== 'day') ||
    !!day.value ||
    location.value === 'inbox' ||
    (location.value === 'folder' && !folderId.value)
  if (!narrowed && (location.value === 'all' || !!folderId.value)) return null
  return shown.value.map((doc) => doc.id)
})

watch(
  () => [view.value, list.hasNextPage.value, list.isFetchingNextPage.value, docs.value.length] as const,
  ([current, hasNext, fetching, count]) => {
    const eager =
      current === 'calendar' ||
      current === 'board' ||
      (current === 'graph' && graphRestrict.value !== null)
    if (eager && hasNext && !fetching && count < 2000) void list.fetchNextPage()
  },
)
</script>

<template>
  <div :class="fillHeight ? 'flex h-full flex-col' : 'flex min-h-full flex-col'">
    <header class="shrink-0 px-4 pt-5 pb-3 md:px-6 md:pt-6">
      <Breadcrumbs v-if="location === 'folder' && chain.length" :chain="chain.slice(0, -1)" class="mb-1" />
      <div class="flex flex-wrap items-center gap-x-4 gap-y-3">
        <div class="min-w-0 flex-1 max-sm:basis-full">
          <h1 class="truncate text-xl font-semibold tracking-tight">{{ title }}</h1>
          <p v-if="location === 'inbox'" class="mt-0.5 text-sm text-muted-foreground">{{ t('browse.inboxSubtitle') }}</p>
          <p v-else-if="!loading && total" class="mt-0.5 text-sm text-muted-foreground tabular">
            {{ t('common.documentsCount', { count: formatNumber(total, locale) }, total) }}
          </p>
        </div>
        <div class="flex items-center gap-1.5">
          <Tip :content="t('views.save')">
            <Button variant="outline" size="sm" data-testid="save-view" @click="saveOpen = true">
              <Bookmark /> <span class="max-sm:sr-only">{{ t('views.save') }}</span>
            </Button>
          </Tip>
          <Tip v-if="location === 'folder'" :content="t('actions.newFolder')" shortcut="N">
            <Button variant="outline" size="sm" @click="ui.requestNewFolder(folderId ?? null)">
              <FolderPlus /> <span class="max-sm:sr-only">{{ t('actions.newFolder') }}</span>
            </Button>
          </Tip>
          <SortMenu v-if="view === 'list' || view === 'gallery' || (view === 'folders' && docs.length)" v-model="sort" />
          <SegmentedControl v-if="view === 'folders'" v-model="layout" :options="layoutOptions" :label="t('browse.view')" icon-only size="sm" />
          <ViewSwitcher v-model="view" :allow-folders="allowFolders" />
        </div>
      </div>
      <DocumentFilterBar class="mt-3" :chips="activeFilters" :show-folder="location !== 'folder'" :docs="docs" @clear-all="clearFilters" />
    </header>

    <EmptyState v-if="folderMissing" :icon="FolderX" :title="t('browse.folderNotFound')">
      <Button variant="outline" @click="$router.push('/folders')">{{ t('browse.root') }}</Button>
    </EmptyState>

    <template v-else>
      <FolderView
        v-if="view === 'folders'"
        :folders="subfolders"
        :docs="shown"
        :selection="selection"
        :layout="layout"
        :parent-id="folderId ?? null"
        :loading="loading || folders.isPending.value"
        :has-more="list.hasNextPage.value"
        :loading-more="list.isFetchingNextPage.value"
        class="flex-1"
        @load-more="loadMore"
      >
        <template #empty>
          <EmptyState :icon="emptyState.icon" :title="emptyState.title" :description="emptyState.body">
            <Button @click="ui.openFilePicker()"><Upload /> {{ t('actions.upload') }}</Button>
          </EmptyState>
        </template>
      </FolderView>

      <TimelineView
        v-else-if="view === 'timeline'"
        class="min-h-0 flex-1"
        :docs="shown"
        :selection="selection"
        :loading="loading"
        :has-more="list.hasNextPage.value"
        :loading-more="list.isFetchingNextPage.value"
        @load-more="loadMore"
      />

      <CalendarView
        v-else-if="view === 'calendar'"
        class="min-h-0 flex-1"
        :docs="docs"
        :loading="loading"
        :loading-more="list.isFetchingNextPage.value"
      />

      <BoardView
        v-else-if="view === 'board'"
        class="min-h-0 flex-1"
        :docs="shown"
        :selection="selection"
        :loading="loading"
        :file-folder-id="location === 'folder' ? (folderId ?? null) : null"
      />

      <GraphView
        v-else-if="view === 'graph'"
        class="min-h-0 flex-1"
        :docs="shown"
        :selection="selection"
        :folder-id="location === 'folder' ? folderId : undefined"
        :restrict-ids="graphRestrict"
        :loading-docs="loading"
      />

      <EmptyState v-else-if="showEmpty" :icon="emptyState.icon" :title="emptyState.title" :description="emptyState.body">
        <Button v-if="activeFilters.length" variant="outline" @click="clearFilters">{{ t('browse.clearFilters') }}</Button>
        <Button v-else-if="location !== 'inbox'" @click="ui.openFilePicker()"><Upload /> {{ t('actions.upload') }}</Button>
        <Button v-else variant="outline" @click="$router.push('/folders')">{{ t('nav.folders') }}</Button>
      </EmptyState>

      <div v-else-if="view === 'list'" class="min-h-0 flex-1 border-t border-border">
        <DocumentTable
          v-model:sort="sort"
          :docs="shown"
          :selection="selection"
          :loading="loading"
          :has-more="list.hasNextPage.value"
          :loading-more="list.isFetchingNextPage.value"
          :hide-folder-column="location === 'folder'"
          @load-more="loadMore"
        />
      </div>

      <div v-else-if="view === 'gallery'" class="min-h-0 flex-1">
        <DocumentGallery
          :docs="shown"
          :selection="selection"
          :loading="loading"
          :has-more="list.hasNextPage.value"
          :loading-more="list.isFetchingNextPage.value"
          @load-more="loadMore"
        />
      </div>
    </template>

    <BulkActionBar :ids="selection.ids.value" @clear="selection.clear()" />
    <SaveViewDialog v-model:open="saveOpen" :query="savedQuery" :view="view" />
  </div>
</template>
