<script setup lang="ts">
import { FileText, FolderPlus, Inbox, LayoutGrid, List, SearchX, Sparkles, Upload, X, FolderX } from '@lucide/vue'
import { onKeyStroke } from '@vueuse/core'
import { computed, watch, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import type { DocumentListParams, DocumentSort } from '@/api'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import Tip from '@/components/ui/Tip.vue'
import ViewSwitcher from '@/components/documents/ViewSwitcher.vue'
import SortMenu from '@/components/documents/SortMenu.vue'
import DocumentTable from '@/components/documents/DocumentTable.vue'
import DocumentGallery from '@/components/documents/DocumentGallery.vue'
import FolderView from '@/components/documents/FolderView.vue'
import BulkActionBar from '@/components/documents/BulkActionBar.vue'
import Breadcrumbs from '@/components/documents/Breadcrumbs.vue'
import TagPill from '@/components/documents/TagPill.vue'
import { useDocumentList, useFolders, useLookups } from '@/queries'
import { childFolders, folderAncestors } from '@/lib/folder-tree'
import { safeColor } from '@/lib/palette'
import { isTypingTarget } from '@/lib/utils'
import { formatNumber } from '@/lib/format'
import { useSelection } from '@/composables/useSelection'
import { useQueryParam } from '@/composables/useQueryState'
import { trashDocuments } from '@/composables/useDocumentActions'
import { useIsMobile } from '@/composables/useBreakpoints'
import { usePreferences, type Layout, type ViewMode } from '@/stores/preferences'
import { useUi } from '@/stores/ui'

const { t, locale } = useI18n()
const route = useRoute()
const prefs = usePreferences()
const ui = useUi()
const isMobile = useIsMobile()
const folders = useFolders()
const lookups = useLookups()

const location = computed(() => route.meta.location ?? 'all')
// vue-router reports an absent optional param as ''
const folderId = computed(() => (typeof route.params.folderId === 'string' && route.params.folderId ? route.params.folderId : undefined))
const locationKey = computed(() => (location.value === 'folder' ? 'folders' : location.value))
const allowFolders = computed(() => location.value === 'folder')

const VIEWS: ViewMode[] = ['folders', 'list', 'gallery', 'timeline', 'calendar', 'graph']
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
const sort = computed<DocumentSort>({
  get: () => (SORTS.includes(sortParam.value as DocumentSort) ? (sortParam.value as DocumentSort) : '-createdAt'),
  set: (v) => (sortParam.value = v === '-createdAt' ? undefined : v),
})

const tagParam = useQueryParam('tag')
const fromParam = useQueryParam('from')
const kindParam = useQueryParam('kind')

const params = computed<DocumentListParams>(() => {
  const p: DocumentListParams = { sort: sort.value }
  if (tagParam.value) p.tagId = tagParam.value
  if (fromParam.value) p.correspondentId = fromParam.value
  if (kindParam.value) p.documentTypeId = kindParam.value
  if (location.value === 'inbox') p.unfiled = true
  if (location.value === 'folder') {
    if (folderId.value) p.folderId = folderId.value
    else p.unfiled = true
  }
  return p
})

const comingSoon = computed(() => ['timeline', 'calendar', 'graph'].includes(view.value))
const list = useDocumentList(params, () => !comingSoon.value)
const docs = computed(() => list.data.value?.pages.flatMap((p) => p.items) ?? [])
const total = computed(() => list.data.value?.pages[0]?.total ?? 0)
const loading = computed(() => list.isPending.value)

const order = computed(() => docs.value.map((d) => d.id))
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
  const out: { key: 'tag' | 'from' | 'kind'; label: string; color?: string; clear: () => void }[] = []
  if (tagParam.value) {
    const tag = l.tags.byId.get(tagParam.value)
    out.push({ key: 'tag', label: tag?.name ?? '…', color: safeColor(tag?.color), clear: () => (tagParam.value = undefined) })
  }
  if (fromParam.value)
    out.push({ key: 'from', label: `${t('terms.from')}: ${l.correspondents.byId.get(fromParam.value)?.name ?? '…'}`, clear: () => (fromParam.value = undefined) })
  if (kindParam.value)
    out.push({ key: 'kind', label: `${t('terms.kind')}: ${l.documentTypes.byId.get(kindParam.value)?.name ?? '…'}`, clear: () => (kindParam.value = undefined) })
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

function clearFilters() {
  tagParam.value = undefined
  fromParam.value = undefined
  kindParam.value = undefined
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
  if (!(e.ctrlKey || e.metaKey) || isTypingTarget(e.target) || comingSoon.value) return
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
  () => !loading.value && !docs.value.length && !(view.value === 'folders' && subfolders.value.length),
)
const fillHeight = computed(() => (view.value === 'list' || view.value === 'gallery') && !showEmpty.value)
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
          <Tip v-if="location === 'folder'" :content="t('actions.newFolder')" shortcut="N">
            <Button variant="outline" size="sm" @click="ui.requestNewFolder(folderId ?? null)">
              <FolderPlus /> <span class="max-sm:sr-only">{{ t('actions.newFolder') }}</span>
            </Button>
          </Tip>
          <SortMenu v-if="view !== 'folders' || docs.length" v-model="sort" />
          <SegmentedControl v-if="view === 'folders'" v-model="layout" :options="layoutOptions" :label="t('browse.view')" icon-only size="sm" />
          <ViewSwitcher v-model="view" :allow-folders="allowFolders" :show-coming-soon="!isMobile" />
        </div>
      </div>
      <div v-if="activeFilters.length" class="mt-3 flex flex-wrap items-center gap-1.5">
        <span class="text-xs text-muted-foreground">{{ t('browse.filteredBy') }}</span>
        <template v-for="f in activeFilters" :key="f.key">
          <TagPill v-if="f.key === 'tag'" :name="f.label" :color="f.color" removable size="md" @remove="f.clear()" />
          <span v-else class="inline-flex h-6 items-center gap-1 rounded-md bg-muted px-2 text-xs font-medium">
            {{ f.label }}
            <button type="button" class="text-muted-foreground hover:text-foreground" :aria-label="t('common.clear')" @click="f.clear()">
              <X class="size-3" />
            </button>
          </span>
        </template>
        <Button variant="link" size="sm" class="ml-1 text-xs" @click="clearFilters">{{ t('browse.clearFilters') }}</Button>
      </div>
    </header>

    <EmptyState v-if="folderMissing" :icon="FolderX" :title="t('browse.folderNotFound')">
      <Button variant="outline" @click="$router.push('/folders')">{{ t('browse.root') }}</Button>
    </EmptyState>

    <EmptyState
      v-else-if="comingSoon"
      :icon="Sparkles"
      :title="t('browse.comingSoonTitle', { view: t(`browse.view${view[0]!.toUpperCase()}${view.slice(1)}`) })"
      :description="t('browse.comingSoonBody')"
    >
      <Button variant="outline" @click="view = allowFolders ? 'folders' : 'list'">{{ t(allowFolders ? 'browse.viewFolders' : 'browse.viewList') }}</Button>
    </EmptyState>

    <template v-else>
      <FolderView
        v-if="view === 'folders'"
        :folders="subfolders"
        :docs="docs"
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

      <EmptyState v-else-if="showEmpty" :icon="emptyState.icon" :title="emptyState.title" :description="emptyState.body">
        <Button v-if="activeFilters.length" variant="outline" @click="clearFilters">{{ t('browse.clearFilters') }}</Button>
        <Button v-else-if="location !== 'inbox'" @click="ui.openFilePicker()"><Upload /> {{ t('actions.upload') }}</Button>
        <Button v-else variant="outline" @click="$router.push('/folders')">{{ t('nav.folders') }}</Button>
      </EmptyState>

      <div v-else-if="view === 'list'" class="min-h-0 flex-1 border-t border-border">
        <DocumentTable
          v-model:sort="sort"
          :docs="docs"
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
          :docs="docs"
          :selection="selection"
          :loading="loading"
          :has-more="list.hasNextPage.value"
          :loading-more="list.isFetchingNextPage.value"
          @load-more="loadMore"
        />
      </div>
    </template>

    <BulkActionBar :ids="selection.ids.value" @clear="selection.clear()" />
  </div>
</template>
