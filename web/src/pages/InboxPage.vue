<script setup lang="ts">
import { Check, ChevronLeft, ChevronRight, Inbox, Trash2 } from '@lucide/vue'
import { PopoverRoot, PopoverTrigger } from 'reka-ui'
import { onKeyStroke } from '@vueuse/core'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import PopoverContent from '@/components/ui/PopoverContent.vue'
import Spinner from '@/components/ui/Spinner.vue'
import PickerPopover from '@/components/common/PickerPopover.vue'
import PdfViewer from '@/components/documents/PdfViewer.vue'
import ImageViewer from '@/components/documents/ImageViewer.vue'
import PageStrip from '@/components/documents/PageStrip.vue'
import SuggestionChips from '@/components/ai/SuggestionChips.vue'
import CustomFields from '@/components/documents/CustomFields.vue'
import MetaField from '@/components/documents/MetaField.vue'
import TagPill from '@/components/documents/TagPill.vue'
import { useDocLookups } from '@/components/documents/useDocLookups'
import { useDocumentTypeOptions, useFolderOptions, useTagOptions } from '@/composables/usePickerOptions'
import { trashDocuments, updateDocument } from '@/composables/useDocumentActions'
import { useIsMobile } from '@/composables/useBreakpoints'
import { formatRelative, isImage, isPdf } from '@/lib/format'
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
import ReviewQueue from '@/components/inbox/ReviewQueue.vue'
import { queryClient, useDocumentList, usePages } from '@/queries'
import EntityPicker from '@/components/common/EntityPicker.vue'
import EntityChips from '@/components/documents/EntityChips.vue'
import { docEntityIds } from '@/lib/entities'
import { invalidateDocumentData } from '@/queries/cache'
import { qk } from '@/queries/keys'

const { t, locale } = useI18n()
const look = useDocLookups()
const isMobile = useIsMobile()
const list = useDocumentList(() => ({ needsReview: true, sort: '-createdAt' }))
const docs = computed(() => list.data.value?.pages.flatMap((p) => p.items) ?? [])
const total = computed(() => list.data.value?.pages[0]?.total ?? docs.value.length)
const index = ref(0)
const current = computed(() => docs.value[index.value])
const pages = usePages(() => (isMobile.value ? undefined : current.value?.id))
const plan = ref<PagePlan | null>(null)
const baseline = ref<PagePlan | null>(null)
const saving = ref(false)
const tagsOpen = ref(false)
const folderOpen = ref(false)
const queueOpen = ref(false)
const pagesOpen = ref(false)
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
const showStrip = computed(() => pagesOpen.value || dirty.value)
const tags = computed(() => (current.value ? (look.card(current.value).tags ?? []) : []))

watch(
  () => ({ id: current.value?.id, n: pages.data.value?.length }),
  (cur, prev) => {
    if (!cur.id) return
    if (cur.id !== prev?.id || (prev?.n == null && (cur.n ?? 0) > 1)) pagesOpen.value = (cur.n ?? 0) > 1
  },
)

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
  if (isMobile.value || isTypingTarget(e.target) || e.metaKey || e.ctrlKey || e.altKey) return
  const key = e.key.toLowerCase()
  if (key === 'j') index.value = Math.min(docs.value.length - 1, index.value + 1)
  else if (key === 'k') index.value = Math.max(0, index.value - 1)
  else if (key === 'e') void markDone()
  else if (key === 't') tagsOpen.value = true
  else if (key === 'f') folderOpen.value = true
  else return
  e.preventDefault()
})
</script>

<template>
  <ReviewQueue v-if="isMobile" />
  <div v-else data-testid="inbox" class="flex h-full min-h-0 flex-col">
    <header class="flex shrink-0 items-center justify-between gap-3 border-b border-border px-4 py-2.5">
      <div class="min-w-0">
        <h1 class="truncate text-[15px] font-semibold tracking-tight">{{ t('inbox.title') }}</h1>
        <p class="truncate text-xs text-muted-foreground">{{ docs.length ? t('inbox.subtitle') : t('inbox.emptyBody') }}</p>
      </div>
      <div v-if="current" class="flex shrink-0 items-center gap-1">
        <PopoverRoot v-model:open="queueOpen">
          <PopoverTrigger
            class="rounded-md px-2 py-1 text-xs text-muted-foreground tabular hover:bg-hover"
            :aria-label="t('inbox.title')"
          >
            {{ position }}
          </PopoverTrigger>
          <PopoverContent align="end" class="max-h-80 w-72 overflow-y-auto p-1">
            <button
              v-for="(doc, i) in docs"
              :key="doc.id"
              type="button"
              class="flex w-full flex-col items-start rounded-md px-2 py-1.5 text-left hover:bg-hover"
              :class="i === index && 'bg-primary-soft text-primary-text'"
              @click="index = i; queueOpen = false"
            >
              <span class="line-clamp-2 text-[13px] font-medium">{{ doc.title || doc.originalFilename }}</span>
              <span class="text-[11px] text-muted-foreground">{{ formatRelative(doc.createdAt, locale) }}</span>
            </button>
          </PopoverContent>
        </PopoverRoot>
        <Button variant="ghost" size="icon" :aria-label="t('inbox.previous')" :disabled="index === 0" @click="index--">
          <ChevronLeft />
        </Button>
        <Button variant="ghost" size="icon" :aria-label="t('inbox.next')" :disabled="index >= docs.length - 1" @click="index++">
          <ChevronRight />
        </Button>
        <Button variant="ghost" size="icon" :aria-label="t('actions.delete')" @click="trash"><Trash2 /></Button>
        <Button size="sm" data-testid="inbox-done" @click="markDone"><Check /> {{ t('inbox.markReviewed') }}</Button>
      </div>
    </header>

    <EmptyState
      v-if="!list.isPending.value && !docs.length"
      :icon="Inbox"
      :title="t('inbox.emptyTitle')"
      :description="t('inbox.emptyBody')"
      class="m-auto"
    />
    <div v-else-if="current" class="flex min-h-0 flex-1 flex-col overflow-y-auto md:grid md:grid-cols-[minmax(0,1fr)_20rem] md:overflow-hidden xl:grid-cols-[14rem_minmax(0,1fr)_20rem]">
      <aside class="hidden min-h-0 flex-col overflow-y-auto border-r border-border xl:flex" data-testid="inbox-list">
        <button
          v-for="(doc, i) in docs"
          :key="doc.id"
          type="button"
          class="flex flex-col items-start gap-0.5 border-l-2 px-3 py-2 text-left"
          :class="i === index ? 'border-primary bg-primary-soft' : 'border-transparent hover:bg-hover'"
          @click="index = i"
        >
          <span class="line-clamp-2 text-[13px] font-medium" :class="i === index && 'text-primary-text'">{{ doc.title || doc.originalFilename }}</span>
          <span class="text-[11px] text-muted-foreground">{{ formatRelative(doc.createdAt, locale) }}</span>
        </button>
      </aside>

      <div class="flex min-h-[45vh] min-w-0 flex-col md:min-h-0 md:overflow-hidden">
        <div data-testid="inbox-preview" class="relative min-h-0 flex-1 bg-muted/40">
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
          <div v-if="showStrip && pages.isPending.value" class="flex h-16 items-center justify-center"><Spinner /></div>
          <PageStrip
            v-else-if="showStrip && plan && plan.pages.length"
            :doc-id="current.id"
            :plan="plan"
            :can-merge="false"
            @change="plan = $event"
          />
          <div class="flex items-center justify-between gap-2 px-3 py-2">
            <button
              v-if="plan?.pages.length"
              type="button"
              class="text-xs font-medium text-muted-foreground hover:text-foreground"
              @click="pagesOpen = !showStrip"
            >
              {{ t('inbox.pageCount', { count: plan.pages.length }, plan.pages.length) }}
              <span class="text-primary-text"> · {{ showStrip ? t('inbox.hidePages') : t('inbox.showPages') }}</span>
            </button>
            <p v-else class="text-xs text-muted-foreground">{{ pages.isPending.value ? '' : t('inbox.noPages') }}</p>
            <div class="ml-auto flex gap-2">
              <Button v-if="index < docs.length - 1" variant="outline" size="sm" @click="mergeDocument">{{ t('inbox.mergeDoc') }}</Button>
              <Button v-if="dirty" size="sm" :loading="saving" @click="savePages">{{ t('inbox.savePages') }}</Button>
            </div>
          </div>
        </div>
      </div>

      <aside class="flex shrink-0 flex-col border-t border-border md:h-full md:min-h-0 md:overflow-hidden md:border-t-0 md:border-l" data-testid="inbox-form">
        <div class="border-b border-border px-4 py-3">
          <p class="text-xs font-medium text-muted-foreground">{{ t('inbox.file') }}</p>
          <h2 class="mt-0.5 line-clamp-2 text-sm font-semibold">{{ current.title || current.originalFilename }}</h2>
          <p class="mt-1 text-[11px] text-muted-foreground">{{ t('inbox.keyboardHint') }}</p>
        </div>
        <div class="flex flex-col gap-3 p-4 md:min-h-0 md:flex-1 md:overflow-y-auto">
          <SuggestionChips v-if="!current.excludeFromAi" :document-id="current.id" />
          <MetaField :label="t('terms.folder')">
            <PickerPopover v-model:open="folderOpen" :model-value="current.folderId" :options="folderOptions" :label="t('picker.selectFolder')" allow-clear @change="updateDocument(current.id, { folderId: ($event as string | null) ?? null })">
              <span v-if="look.folder(current)" class="truncate">{{ look.folder(current) }}</span>
              <span v-else class="text-subtle-foreground">{{ t('common.none') }}</span>
            </PickerPopover>
          </MetaField>
          <MetaField :label="t('terms.tags')">
            <PickerPopover v-model:open="tagsOpen" :model-value="current.tagIds" :options="tagOptions" :label="t('picker.selectTags')" multiple @change="updateDocument(current.id, { tagIds: ($event as string[]) ?? [] })">
              <span v-if="tags.length" class="flex min-w-0 flex-wrap gap-1">
                <TagPill v-for="tag in tags" :key="tag.id" :name="tag.name" :color="tag.color" />
              </span>
              <span v-else class="text-subtle-foreground">{{ t('common.none') }}</span>
            </PickerPopover>
          </MetaField>
          <MetaField :label="t('terms.kind')">
            <PickerPopover :model-value="current.documentTypeId" :options="typeOptions" :label="t('picker.selectKind')" allow-clear @change="updateDocument(current.id, { documentTypeId: ($event as string | null) ?? null })">
              <span v-if="look.documentType(current)" class="truncate">{{ look.documentType(current) }}</span>
              <span v-else class="text-subtle-foreground">{{ t('common.none') }}</span>
            </PickerPopover>
          </MetaField>
          <MetaField :label="t('document.entities')">
            <EntityPicker :model-value="docEntityIds(current)" :label="t('entities.select')" @change="updateDocument(current.id, { entityIds: $event })">
              <EntityChips v-if="docEntityIds(current).length" :ids="docEntityIds(current)" :max="3" class="min-w-0" />
              <span v-else class="text-subtle-foreground">{{ t('common.none') }}</span>
            </EntityPicker>
          </MetaField>
          <CustomFields :doc="current" />
        </div>
      </aside>
    </div>
    <div v-else class="flex flex-1 items-center justify-center"><Spinner /></div>
  </div>
</template>
