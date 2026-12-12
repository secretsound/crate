<script setup lang="ts">
import { Check, ChevronLeft, ChevronRight, Inbox, Trash2 } from '@lucide/vue'
import { onKeyStroke } from '@vueuse/core'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Spinner from '@/components/ui/Spinner.vue'
import PickerPopover from '@/components/common/PickerPopover.vue'
import PdfViewer from '@/components/documents/PdfViewer.vue'
import ImageViewer from '@/components/documents/ImageViewer.vue'
import PageStrip from '@/components/documents/PageStrip.vue'
import SuggestionChips from '@/components/ai/SuggestionChips.vue'
import CustomFields from '@/components/documents/CustomFields.vue'
import { useDocumentTypeOptions, useFolderOptions, useTagOptions } from '@/composables/usePickerOptions'
import { trashDocuments, updateDocument } from '@/composables/useDocumentActions'
import { useIsMobile } from '@/composables/useBreakpoints'
import { isImage, isPdf } from '@/lib/format'
import { notify, notifyError } from '@/lib/notify'
import {
  applyBlankSuggestion,
  hasBlankSeparators,
  isDirty,
  planFromPages,
  splitStarts,
  toEdits,
  type PagePlan,
} from '@/lib/page-edit'
import { isTypingTarget } from '@/lib/utils'
import { queryClient, useDocumentList, usePages } from '@/queries'
import EntityPicker from '@/components/common/EntityPicker.vue'
import EntityChips from '@/components/documents/EntityChips.vue'
import { docEntityIds } from '@/lib/entities'
import { invalidateDocumentData } from '@/queries/cache'
import { qk } from '@/queries/keys'

const { t } = useI18n()
const isMobile = useIsMobile()
const list = useDocumentList(() => ({ needsReview: true, sort: '-createdAt' }))
const docs = computed(() => list.data.value?.pages.flatMap((p) => p.items) ?? [])
const total = computed(() => list.data.value?.pages[0]?.total ?? docs.value.length)
const index = ref(0)
const current = computed(() => docs.value[index.value])
const pages = usePages(() => current.value?.id)
const plan = ref<PagePlan | null>(null)
const baseline = ref<PagePlan | null>(null)
const saving = ref(false)
const tagsOpen = ref(false)
const folderOpen = ref(false)
const dragX = ref(0)
const folderOptions = useFolderOptions()
const tagOptions = useTagOptions()
const typeOptions = useDocumentTypeOptions()

watch(docs, (items) => {
  if (index.value >= items.length) index.value = Math.max(0, items.length - 1)
})

watch(
  () => [current.value?.id, pages.data.value] as const,
  () => {
    const items = pages.data.value
    if (!current.value || !items) {
      plan.value = null
      baseline.value = null
      return
    }
    plan.value = planFromPages(items)
    baseline.value = planFromPages(items)
  },
)

const viewer = computed<'pdf' | 'image' | 'none'>(() => {
  const doc = current.value
  if (!doc) return 'none'
  if (isImage(doc.mimeType) && !doc.hasArchive) return 'image'
  if (isPdf(doc.mimeType) || doc.hasArchive) return 'pdf'
  return 'none'
})
const dirty = computed(() => (plan.value && baseline.value ? isDirty(plan.value, baseline.value) : false))
const blank = computed(() => (plan.value ? hasBlankSeparators(plan.value) : false))
const position = computed(() => (docs.value.length ? `${index.value + 1} / ${total.value}` : ''))

async function refresh(id?: string) {
  if (id) {
    await queryClient.invalidateQueries({ queryKey: qk.pages(id) })
    await queryClient.invalidateQueries({ queryKey: qk.versions(id) })
  }
  await invalidateDocumentData(queryClient)
}

async function savePages() {
  const doc = current.value
  if (!doc || !plan.value || saving.value) return
  saving.value = true
  try {
    const starts = splitStarts(plan.value).filter((n) => n > 1)
    await api.documents.arrange(doc.id, { pages: toEdits(plan.value), splitAt: starts })
    notify(t('inbox.saved'))
    await refresh(doc.id)
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  } finally {
    saving.value = false
  }
}

async function markDone() {
  const doc = current.value
  if (!doc) return
  await updateDocument(doc.id, { needsReview: false })
  notify(t('inbox.reviewed'))
}

function trash() {
  const doc = current.value
  if (!doc) return
  void trashDocuments([doc.id])
}

async function mergeDocument() {
  const doc = current.value
  const next = docs.value[index.value + 1]
  if (!doc || !next) return
  try {
    await api.documents.merge([doc.id, next.id])
    notify(t('inbox.merged'))
    await refresh(doc.id)
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

function applyBlank() {
  if (plan.value) plan.value = applyBlankSuggestion(plan.value)
}

onKeyStroke(['j', 'J', 'k', 'K', 'e', 'E', 't', 'T', 'f', 'F'], (e) => {
  if (isTypingTarget(e.target) || e.metaKey || e.ctrlKey || e.altKey) return
  const key = e.key.toLowerCase()
  if (key === 'j') index.value = Math.min(docs.value.length - 1, index.value + 1)
  else if (key === 'k') index.value = Math.max(0, index.value - 1)
  else if (key === 'e') void markDone()
  else if (key === 't') tagsOpen.value = true
  else if (key === 'f') folderOpen.value = true
  else return
  e.preventDefault()
})

let originX = 0
function pointerDown(e: PointerEvent) {
  originX = e.clientX
  dragX.value = 0
}
function pointerMove(e: PointerEvent) {
  if (!originX) return
  dragX.value = e.clientX - originX
}
function pointerUp() {
  if (dragX.value > 96) void markDone()
  else if (dragX.value < -96) trash()
  dragX.value = 0
  originX = 0
}
</script>

<template>
  <div data-testid="inbox" class="flex h-full min-h-0 flex-col">
    <header class="flex h-14 shrink-0 items-center justify-between gap-3 border-b border-border px-4">
      <div class="min-w-0">
        <h1 class="truncate text-[15px] font-semibold tracking-tight">{{ t('inbox.title') }}</h1>
        <p class="text-xs text-muted-foreground">{{ t('inbox.subtitle') }}</p>
      </div>
      <div class="flex items-center gap-1">
        <span class="px-2 text-xs tabular text-muted-foreground">{{ position }}</span>
        <Button variant="ghost" size="icon" :aria-label="t('inbox.previous')" :disabled="index === 0" @click="index--">
          <ChevronLeft />
        </Button>
        <Button variant="ghost" size="icon" :aria-label="t('inbox.next')" :disabled="index >= docs.length - 1" @click="index++">
          <ChevronRight />
        </Button>
      </div>
    </header>

    <EmptyState
      v-if="!list.isPending.value && !docs.length"
      :icon="Inbox"
      :title="t('inbox.emptyTitle')"
      :description="t('inbox.emptyBody')"
      class="m-auto"
    />
    <div v-else-if="current" class="grid min-h-0 flex-1 overflow-y-auto md:overflow-hidden md:grid-cols-[16rem_minmax(0,1fr)] xl:grid-cols-[16rem_minmax(0,1fr)_20rem]">
      <aside class="hidden min-h-0 flex-col overflow-y-auto border-r border-border md:flex" data-testid="inbox-list">
        <button
          v-for="(doc, i) in docs"
          :key="doc.id"
          type="button"
          :class="i === index ? 'bg-primary-soft text-primary-text' : 'hover:bg-hover'"
          class="truncate px-3 py-2 text-left text-[13px]"
          @click="index = i"
        >
          {{ doc.title || doc.originalFilename }}
        </button>
      </aside>

      <div class="flex min-h-[28rem] min-w-0 flex-col md:min-h-0">
        <div
          data-testid="inbox-preview"
          class="relative min-h-0 flex-1 bg-muted/40"
          :style="isMobile ? { transform: `translateX(${dragX}px)` } : undefined"
          @pointerdown="isMobile && pointerDown($event)"
          @pointermove="isMobile && pointerMove($event)"
          @pointerup="isMobile && pointerUp()"
          @pointercancel="pointerUp"
        >
          <p v-if="isMobile" class="pointer-events-none absolute inset-x-0 top-2 text-center text-[11px] text-muted-foreground">
            {{ t('inbox.swipeHint') }}
          </p>
          <PdfViewer v-if="viewer === 'pdf'" :key="current.id" :src="api.documents.previewUrl(current.id)" />
          <ImageViewer v-else-if="viewer === 'image'" :src="api.documents.previewUrl(current.id)" :alt="current.title" />
          <EmptyState v-else :icon="Inbox" :title="current.title" class="h-full" />
        </div>

        <div v-if="blank" data-testid="blank-suggestion" class="flex items-center justify-between gap-3 border-t border-border bg-primary-soft px-3 py-2">
          <div>
            <p class="text-[13px] font-medium">{{ t('inbox.blankTitle') }}</p>
            <p class="text-xs text-muted-foreground">{{ t('inbox.blankBody') }}</p>
          </div>
          <Button size="sm" variant="outline" @click="applyBlank">{{ t('inbox.applyBlank') }}</Button>
        </div>

        <div class="border-t border-border bg-surface">
          <div v-if="pages.isPending.value" class="flex h-24 items-center justify-center"><Spinner /></div>
          <PageStrip
            v-else-if="plan && plan.pages.length"
            :doc-id="current.id"
            :plan="plan"
            :can-merge="index < docs.length - 1"
            @change="plan = $event"
            @merge-document="mergeDocument"
          />
          <p v-else class="px-3 py-4 text-xs text-muted-foreground">{{ t('inbox.noPages') }}</p>
          <div class="flex items-center justify-between gap-2 border-t border-border px-3 py-2">
            <p class="hidden text-[11px] text-muted-foreground sm:block">{{ t('inbox.keyboardHint') }}</p>
            <div class="ml-auto flex gap-2">
              <Button variant="outline" size="sm" :disabled="!dirty || saving" :loading="saving" @click="savePages">{{ t('inbox.savePages') }}</Button>
              <Button size="sm" @click="markDone"><Check /> {{ t('inbox.markReviewed') }}</Button>
              <Button variant="ghost" size="icon" :aria-label="t('actions.delete')" @click="trash"><Trash2 /></Button>
            </div>
          </div>
        </div>
      </div>

      <aside class="flex min-h-0 flex-col gap-4 overflow-y-auto border-t border-border p-4 xl:border-t-0 xl:border-l" data-testid="inbox-form">
        <h2 class="text-xs font-medium text-muted-foreground">{{ t('inbox.file') }}</h2>
        <SuggestionChips v-if="!current.excludeFromAi" :document-id="current.id" />
        <PickerPopover v-model:open="folderOpen" :model-value="current.folderId" :options="folderOptions" :label="t('picker.selectFolder')" allow-clear @change="updateDocument(current.id, { folderId: ($event as string | null) ?? null })">
          <span class="truncate">{{ t('terms.folder') }}</span>
        </PickerPopover>
        <PickerPopover v-model:open="tagsOpen" :model-value="current.tagIds" :options="tagOptions" :label="t('picker.selectTags')" multiple @change="updateDocument(current.id, { tagIds: ($event as string[]) ?? [] })">
          <span class="truncate">{{ t('terms.tags') }}</span>
        </PickerPopover>
        <PickerPopover :model-value="current.documentTypeId" :options="typeOptions" :label="t('picker.selectKind')" allow-clear @change="updateDocument(current.id, { documentTypeId: ($event as string | null) ?? null })">
          <span class="truncate">{{ t('terms.kind') }}</span>
        </PickerPopover>
        <EntityPicker :model-value="docEntityIds(current)" :label="t('entities.select')" @change="updateDocument(current.id, { entityIds: $event })">
          <span class="shrink-0">{{ t('document.entities') }}</span>
          <EntityChips :ids="docEntityIds(current)" :max="3" class="min-w-0 flex-1 justify-end" />
        </EntityPicker>
        <CustomFields :doc="current" />
      </aside>
    </div>
    <div v-else class="flex flex-1 items-center justify-center"><Spinner /></div>
  </div>
</template>
