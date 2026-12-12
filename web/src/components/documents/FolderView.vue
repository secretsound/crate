<script setup lang="ts">
import { useIntersectionObserver } from '@vueuse/core'
import { FolderOpen, FolderPlus, Link2, Pencil, Trash2, Upload } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { Document, Folder, ID } from '@/api'
import Skeleton from '@/components/ui/Skeleton.vue'
import Spinner from '@/components/ui/Spinner.vue'
import type { MenuAction } from '@/components/ui/actions'
import PromptDialog from '@/components/common/PromptDialog.vue'
import DocumentCard from './DocumentCard.vue'
import DocumentThumb from './DocumentThumb.vue'
import FolderTile from './FolderTile.vue'
import ContextMenu from './ContextMenu.vue'
import StatusBadge from './StatusBadge.vue'
import { useDocLookups } from './useDocLookups'
import type { Selection } from '@/composables/useSelection'
import { useDocumentMenu } from '@/composables/useDocumentMenu'
import { deleteFolder, renameFolder } from '@/composables/useFolderActions'
import { useAccessUi } from '@/stores/access'
import { useUi } from '@/stores/ui'
import { startDocumentDrag } from '@/lib/dnd'
import { formatBytes, formatDate } from '@/lib/format'
import { cn } from '@/lib/utils'
import { notify } from '@/lib/notify'

defineOptions({ inheritAttrs: false })

const props = defineProps<{
  folders: Folder[]
  docs: Document[]
  selection: Selection
  layout: 'grid' | 'list'
  parentId: ID | null
  loading?: boolean
  hasMore?: boolean
  loadingMore?: boolean
}>()
const emit = defineEmits<{ loadMore: [] }>()

const { t, locale } = useI18n()
const router = useRouter()
const ui = useUi()
const accessUi = useAccessUi()
const look = useDocLookups()
const { actionsFor } = useDocumentMenu()

const sentinel = ref<HTMLElement>()
useIntersectionObserver(sentinel, ([entry]) => {
  if (entry?.isIntersecting && props.hasMore && !props.loadingMore) emit('loadMore')
})

// --- context menu ---------------------------------------------------------
type Target = { kind: 'background' } | { kind: 'folder'; folder: Folder } | { kind: 'docs'; ids: ID[] }
const target = ref<Target>({ kind: 'background' })

function resetTarget() {
  target.value = { kind: 'background' }
}
function targetFolder(folder: Folder) {
  props.selection.clear()
  target.value = { kind: 'folder', folder }
}
function targetDoc(doc: Document) {
  props.selection.focusFor(doc.id)
  target.value = { kind: 'docs', ids: props.selection.ids.value.length ? props.selection.ids.value : [doc.id] }
}

const renaming = ref<Folder | null>(null)
const renameOpen = computed({
  get: () => !!renaming.value,
  set: (v) => {
    if (!v) renaming.value = null
  },
})

async function submitRename(name: string) {
  const f = renaming.value
  renaming.value = null
  if (f && name !== f.name) {
    await renameFolder(f.id, name)
    notify(t('toasts.folderRenamed'))
  }
}

const menuItems = computed<MenuAction[]>(() => {
  const tg = target.value
  if (tg.kind === 'docs') return actionsFor(tg.ids, { onDone: () => props.selection.clear(), selection: props.selection })
  if (tg.kind === 'folder') {
    const f = tg.folder
    return [
      { id: 'open', label: t('actions.open'), icon: FolderOpen, onSelect: () => void router.push(`/folders/${f.id}`) },
      { id: 'rename', label: t('actions.rename'), icon: Pencil, onSelect: () => (renaming.value = f) },
      { id: 'sub', label: t('actions.newSubfolder'), icon: FolderPlus, onSelect: () => ui.requestNewFolder(f.id) },
      { id: 'share', label: t('access.share.action'), icon: Link2, onSelect: () => accessUi.openShare({ kind: 'folder', folderId: f.id, title: f.name }) },
      {
        id: 'delete',
        label: t('actions.deleteFolder'),
        icon: Trash2,
        destructive: true,
        separatorBefore: true,
        onSelect: () => deleteFolder(f.id),
      },
    ]
  }
  return [
    { id: 'new', label: t('actions.newFolder'), icon: FolderPlus, shortcut: 'N', onSelect: () => ui.requestNewFolder(props.parentId) },
    { id: 'upload', label: t('actions.uploadHere'), icon: Upload, shortcut: 'U', onSelect: () => ui.openFilePicker() },
  ]
})

// --- documents --------------------------------------------------------------
function onDocClick(doc: Document, e: MouseEvent) {
  if (props.selection.click(doc.id, e)) return
  void router.push(`/documents/${doc.id}`)
}

function onDragStart(doc: Document, e: DragEvent) {
  startDocumentDrag(e, props.selection.isSelected(doc.id) ? props.selection.ids.value : [doc.id], doc.title)
}
</script>

<template>
  <ContextMenu :items="menuItems">
    <div v-bind="$attrs" class="min-h-full px-4 pt-1 pb-24 md:px-6" @contextmenu.capture="resetTarget">
      <template v-if="loading">
        <div class="mb-6 grid grid-cols-[repeat(auto-fill,minmax(200px,1fr))] gap-3">
          <Skeleton v-for="i in 4" :key="i" class="h-14 rounded-lg" />
        </div>
        <div class="grid grid-cols-[repeat(auto-fill,minmax(168px,1fr))] gap-3">
          <Skeleton v-for="i in 8" :key="i" class="aspect-[3/4.4] rounded-lg" />
        </div>
      </template>

      <template v-else>
        <section v-if="folders.length" class="mb-6" :aria-label="t('browse.subfolders')">
          <h2 class="mb-2 text-xs font-medium text-muted-foreground">{{ t('browse.subfolders') }}</h2>
          <div
            :class="
              layout === 'grid'
                ? 'grid grid-cols-[repeat(auto-fill,minmax(200px,1fr))] gap-3'
                : 'overflow-hidden rounded-lg border border-border [&>*:last-child]:border-b-0'
            "
          >
            <FolderTile v-for="f in folders" :key="f.id" :folder="f" :layout="layout" @contextmenu="targetFolder(f)" />
          </div>
        </section>

        <section v-if="docs.length" :aria-label="t('browse.documents')">
          <h2 v-if="folders.length" class="mb-2 text-xs font-medium text-muted-foreground">{{ t('browse.documents') }}</h2>
          <div v-if="layout === 'grid'" class="grid grid-cols-[repeat(auto-fill,minmax(168px,1fr))] gap-3">
            <a
              v-for="doc in docs"
              :key="doc.id"
              :href="router.resolve(`/documents/${doc.id}`).href"
              draggable="true"
              class="rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring"
              @click.prevent="onDocClick(doc, $event)"
              @contextmenu="targetDoc(doc)"
              @dragstart="onDragStart(doc, $event)"
            >
              <DocumentCard
                :doc="doc"
                :selected="selection.isSelected(doc.id)"
                :selection-mode="selection.count.value > 0"
                :lookups="look.card(doc)"
                @toggle="selection.toggle(doc.id)"
              />
            </a>
          </div>
          <div v-else class="overflow-hidden rounded-lg border border-border">
            <a
              v-for="doc in docs"
              :key="doc.id"
              :href="router.resolve(`/documents/${doc.id}`).href"
              draggable="true"
              :class="
                cn(
                  'flex h-12 items-center gap-3 border-b border-border px-3 text-[13px] outline-none last:border-b-0 focus-visible:bg-hover',
                  selection.isSelected(doc.id) ? 'bg-primary-soft' : 'hover:bg-hover/60',
                )
              "
              @click.prevent="onDocClick(doc, $event)"
              @contextmenu="targetDoc(doc)"
              @dragstart="onDragStart(doc, $event)"
            >
              <DocumentThumb :doc="doc" class="h-9 w-7 shrink-0 rounded-sm border border-border" />
              <span class="min-w-0 flex-1 truncate font-medium">{{ doc.title }}</span>
              <StatusBadge :status="doc.status" hide-ready />
              <span class="hidden w-40 truncate text-muted-foreground md:block">{{ look.correspondent(doc) }}</span>
              <span class="hidden w-28 text-muted-foreground tabular sm:block">{{
                formatDate(doc.documentDate ?? doc.createdAt, locale)
              }}</span>
              <span class="hidden w-16 text-right text-muted-foreground tabular lg:block">{{ formatBytes(doc.size, locale) }}</span>
            </a>
          </div>
        </section>

        <slot v-if="!folders.length && !docs.length" name="empty" />

        <div ref="sentinel" class="h-px" />
        <div v-if="loadingMore" class="flex items-center justify-center gap-2 py-4 text-xs text-muted-foreground">
          <Spinner /> {{ t('browse.loadingMore') }}
        </div>
      </template>
    </div>
  </ContextMenu>

  <PromptDialog
    v-model:open="renameOpen"
    :title="t('dialogs.renameFolderTitle')"
    :label="t('dialogs.folderName')"
    :initial="renaming?.name"
    :confirm-label="t('common.save')"
    @submit="submitRename"
  />
</template>
