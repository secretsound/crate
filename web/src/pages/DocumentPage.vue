<script setup lang="ts">
import { DropdownMenuRoot, DropdownMenuTrigger, TabsContent, TabsRoot } from 'reka-ui'
import { AlertCircle, ArrowLeft, Download, EyeOff, FileQuestion, FileText, Lock, MoreHorizontal, ShieldAlert } from '@lucide/vue'
import { useStorage } from '@vueuse/core'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Spinner from '@/components/ui/Spinner.vue'
import Tip from '@/components/ui/Tip.vue'
import TabsList from '@/components/ui/TabsList.vue'
import TabsTrigger from '@/components/ui/TabsTrigger.vue'
import DropdownMenuContent from '@/components/ui/DropdownMenuContent.vue'
import ActionMenuItems from '@/components/ui/ActionMenuItems.vue'
import KeyFactsCard from '@/components/smart/KeyFactsCard.vue'
import TranslatedText from '@/components/smart/TranslatedText.vue'
import PiiDialog from '@/components/smart/PiiDialog.vue'
import { boxesByPage } from '@/lib/pii'
import { usePii } from '@/queries/smart'
import PdfViewer from '@/components/documents/PdfViewer.vue'
import ImageViewer from '@/components/documents/ImageViewer.vue'
import MetadataPanel from '@/components/documents/MetadataPanel.vue'
import RelationsPanel from '@/components/documents/RelationsPanel.vue'
import VersionsPanel from '@/components/documents/VersionsPanel.vue'
import InlineTitle from '@/components/documents/InlineTitle.vue'
import StatusBadge from '@/components/documents/StatusBadge.vue'
import PaperBadge from '@/components/capture/PaperBadge.vue'
import ActivityList from '@/components/access/ActivityList.vue'
import { guardDownloadClick, requestReauth, reauthEpoch, useReauthState } from '@/lib/reauth'
import { qk, queryClient, useDocument, useDocumentContent } from '@/queries'
import { useDocumentActivity } from '@/queries/access'
import { trashDocuments, updateDocument } from '@/composables/useDocumentActions'
import { useDocumentMenu } from '@/composables/useDocumentMenu'
import { useIsMobile } from '@/composables/useBreakpoints'
import { isImage, isPdf } from '@/lib/format'
import { notify, notifyError } from '@/lib/notify'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const isMobile = useIsMobile()
const { actionsFor } = useDocumentMenu()

const id = computed(() => String(route.params.id))
const query = useDocument(id)
const doc = computed(() => query.data.value)
const notFound = computed(() => query.error.value instanceof api.ApiError && query.error.value.isNotFound)

const tab = ref<'preview' | 'details' | 'text' | 'activity' | 'related' | 'versions'>('preview')
watch(isMobile, (m) => {
  if (!m && tab.value === 'details') tab.value = 'preview'
})
const content = useDocumentContent(id, () => tab.value === 'text')
const activity = useDocumentActivity(id, () => tab.value === 'activity')
const { fresh } = useReauthState()
const sensitive = computed(() => doc.value?.sensitivity === 'sensitive' || doc.value?.sensitivity === 'secret')
const locked = computed(() => sensitive.value && !fresh.value)
// Opening the page of a sensitive document asks for re-authentication once.
watch(
  () => [doc.value?.id, sensitive.value] as const,
  ([, s]) => {
    if (s && !fresh.value) void requestReauth()
  },
  { immediate: true },
)

// Personal data: listed in a dialog and optionally blurred in the preview (per user, this browser).
const pii = usePii(id, () => doc.value?.updatedAt, () => doc.value?.status === 'ready' && !locked.value)
const piiOpen = ref(false)
const piiMask = useStorage('crate.pii.mask', false)
const piiCount = computed(() => pii.data.value?.findings.length ?? 0)
const piiMasks = computed(() => (piiMask.value && pii.data.value?.mode === 'boxes' ? boxesByPage(pii.data.value.findings) : undefined))

const processing = computed(() => doc.value && (doc.value.status === 'pending' || doc.value.status === 'processing'))
const retrying = ref(false)

async function retryProcessing() {
  const current = doc.value
  if (!current || retrying.value) return
  retrying.value = true
  try {
    await api.documents.reprocess(current.id)
    notify(t('document.retryQueued'))
    await queryClient.invalidateQueries({ queryKey: qk.document(current.id) })
    await queryClient.invalidateQueries({ queryKey: qk.stats })
    await queryClient.invalidateQueries({ queryKey: qk.documentLists() })
  } catch (err) {
    if (err instanceof api.ApiError && err.status === 409) notify(t('document.retryBusy'))
    else notifyError(t('toasts.updateFailed'), err)
  } finally {
    retrying.value = false
  }
}
const imageFallback = ref(false)
const viewer = computed<'pdf' | 'image' | 'none'>(() => {
  const d = doc.value
  if (!d) return 'none'
  if (isImage(d.mimeType) && (!d.hasArchive || imageFallback.value)) return 'image'
  if (isPdf(d.mimeType) || d.hasArchive) return 'pdf'
  return 'none'
})
const previewSrc = computed(() => (doc.value ? `${api.documents.previewUrl(doc.value.id)}?v=${encodeURIComponent(doc.value.updatedAt)}-${reauthEpoch.value}` : ''))

const moreActions = computed(() => (doc.value ? actionsFor([doc.value.id], { includeOpen: false }).filter((a) => a.id !== 'delete') : []))

function back() {
  if (window.history.state?.back) router.back()
  else void router.push('/documents')
}

async function remove() {
  if (!doc.value) return
  const d = doc.value
  back()
  await trashDocuments([d.id])
}

const guardDownload = (e: MouseEvent) => guardDownloadClick(e, sensitive.value)

async function copyText() {
  const text = content.data.value?.text
  if (!text) return
  await navigator.clipboard.writeText(text)
  notify(t('toasts.copied'))
}
</script>

<template>
  <div class="flex h-full flex-col">
    <EmptyState v-if="notFound" :icon="FileQuestion" :title="t('document.notFoundTitle')" :description="t('document.notFoundBody')" class="flex-1">
      <Button variant="outline" @click="router.push('/documents')">{{ t('nav.allDocuments') }}</Button>
      <Button variant="ghost" @click="router.push('/trash')">{{ t('document.goToTrash') }}</Button>
    </EmptyState>

    <template v-else>
      <header class="flex h-14 shrink-0 items-center gap-2 border-b border-border px-2 md:px-4">
        <Tip :content="t('document.back')">
          <Button variant="ghost" size="icon" :aria-label="t('document.back')" @click="back"><ArrowLeft /></Button>
        </Tip>
        <div class="flex min-w-0 flex-1 items-center gap-2">
          <InlineTitle v-if="doc" :value="doc.title" @save="updateDocument(doc.id, { title: $event }).catch(() => {})" />
          <Skeleton v-else class="h-6 w-64" />
          <StatusBadge v-if="doc" :status="doc.status" hide-ready />
          <Button
            v-if="doc && (processing || doc.status === 'failed')"
            variant="outline"
            size="sm"
            class="shrink-0"
            :loading="retrying"
            data-testid="retry-processing"
            @click="retryProcessing"
          >
            {{ t('common.retry') }}
          </Button>
          <PaperBadge v-if="doc" :status="doc.paper" hide-unknown />
        </div>
        <div v-if="doc" class="flex items-center gap-1">
          <Tip v-if="piiCount > 0" :content="t('smart.pii.button')">
            <Button variant="ghost" size="icon" class="relative" :aria-label="t('smart.pii.button')" data-testid="pii-button" @click="piiOpen = true">
              <EyeOff />
              <span class="absolute top-1 right-1 rounded-full bg-warning px-1 text-[10px] leading-4 font-semibold text-white tabular">{{ piiCount }}</span>
            </Button>
          </Tip>
          <Tip :content="t('actions.downloadOriginal')">
            <Button variant="ghost" size="icon" as="a" :href="api.documents.downloadUrl(doc.id, true)" download :aria-label="t('actions.downloadOriginal')" @click="guardDownload">
              <Download />
            </Button>
          </Tip>
          <DropdownMenuRoot>
            <DropdownMenuTrigger as-child>
              <Button variant="ghost" size="icon" :aria-label="t('common.moreActions')"><MoreHorizontal /></Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <ActionMenuItems
                :items="[
                  ...moreActions,
                  { id: 'delete', label: t('actions.delete'), destructive: true, separatorBefore: true, onSelect: remove },
                ]"
                kind="dropdown"
              />
            </DropdownMenuContent>
          </DropdownMenuRoot>
        </div>
      </header>

      <div v-if="doc?.supersededBy" class="flex items-center justify-between gap-3 border-b border-border bg-muted px-4 py-2 text-sm">
        <span>{{ t('document.superseded') }}</span>
        <RouterLink :to="`/documents/${doc.supersededBy}`" class="font-medium text-primary-text hover:underline">{{ t('document.newerVersion') }}</RouterLink>
      </div>

      <div
        v-if="sensitive && doc"
        class="flex items-center justify-between gap-3 border-b border-border px-4 py-2 text-sm"
        :class="doc.sensitivity === 'secret' ? 'bg-destructive-soft text-destructive' : 'bg-warning-soft text-warning'"
        data-testid="sensitivity-banner"
      >
        <span class="flex items-center gap-2">
          <Lock v-if="locked" class="size-4" /><ShieldAlert v-else class="size-4" />
          {{ locked ? t(`access.sensitivity.${doc.sensitivity}Banner`) : t('access.sensitivity.unlockedBanner') }}
        </span>
        <Button v-if="locked" variant="outline" size="sm" data-testid="reveal" @click="requestReauth()">{{ t('access.reauth.reveal') }}</Button>
      </div>

      <PiiDialog
        v-if="doc"
        v-model:open="piiOpen"
        v-model:mask="piiMask"
        :doc-id="doc.id"
        :report="pii.data.value"
        :loading="pii.isPending.value"
        :failed="pii.isError.value"
      />
      <KeyFactsCard v-if="doc && doc.status === 'ready'" :doc-id="doc.id" />

      <div class="flex min-h-0 flex-1" :class="doc?.supersededBy && 'opacity-80'">
        <TabsRoot v-model="tab" class="flex min-w-0 flex-1 flex-col" :unmount-on-hide="false">
          <div class="flex h-12 shrink-0 items-center overflow-x-auto overflow-y-hidden border-b border-border px-3 md:px-4">
            <TabsList class="shrink-0">
              <TabsTrigger value="preview">{{ t('document.preview') }}</TabsTrigger>
              <TabsTrigger v-if="isMobile" value="details">{{ t('document.details') }}</TabsTrigger>
              <TabsTrigger value="text">{{ t('document.text') }}</TabsTrigger>
              <TabsTrigger value="activity" data-testid="tab-activity">{{ t('access.activity.tab') }}</TabsTrigger>
              <TabsTrigger value="related" data-testid="tab-related">{{ t('relations.title') }}</TabsTrigger>
              <TabsTrigger value="versions" data-testid="tab-versions">{{ t('versions.title') }}</TabsTrigger>
            </TabsList>
          </div>

          <TabsContent value="preview" class="min-h-0 flex-1 data-[state=inactive]:hidden">
            <div v-if="query.isPending.value" class="flex h-full items-center justify-center bg-muted/50"><Spinner class="size-5" /></div>
            <EmptyState
              v-else-if="doc && processing"
              :icon="Spinner"
              :title="t('document.processingTitle')"
              :description="t('document.processingBody')"
              class="h-full bg-muted/50"
            >
              <Button variant="outline" :loading="retrying" @click="retryProcessing">{{ t('common.retry') }}</Button>
            </EmptyState>
            <EmptyState
              v-else-if="doc && doc.status === 'failed' && !doc.hasArchive"
              :icon="AlertCircle"
              :title="t('document.failedTitle')"
              :description="doc.error ?? undefined"
              class="h-full bg-muted/50"
            >
              <Button variant="outline" :loading="retrying" @click="retryProcessing">{{ t('common.retry') }}</Button>
              <Button variant="outline" as="a" :href="api.documents.downloadUrl(doc.id, true)" download @click="guardDownload">
                <Download /> {{ t('actions.downloadOriginal') }}
              </Button>
            </EmptyState>
            <PdfViewer
              v-else-if="viewer === 'pdf'"
              :key="previewSrc"
              :src="previewSrc"
              :masks="piiMasks"
              @error="doc && isImage(doc.mimeType) && (imageFallback = true)"
            />
            <ImageViewer v-else-if="viewer === 'image' && doc" :src="previewSrc" :alt="doc.title" />
            <EmptyState v-else-if="doc" :icon="FileText" :title="t('document.noPreview')" class="h-full bg-muted/50">
              <Button variant="outline" as="a" :href="api.documents.downloadUrl(doc.id, true)" download @click="guardDownload">
                <Download /> {{ t('actions.downloadOriginal') }}
              </Button>
            </EmptyState>
          </TabsContent>

          <TabsContent v-if="isMobile" value="details" class="min-h-0 flex-1 overflow-y-auto p-4 data-[state=inactive]:hidden">
            <MetadataPanel v-if="doc" :doc="doc" @delete="remove" />
          </TabsContent>

          <TabsContent value="text" class="relative min-h-0 flex-1 overflow-y-auto data-[state=inactive]:hidden">
            <div class="mx-auto max-w-3xl px-4 py-6 md:px-8">
              <div v-if="content.isPending.value" class="space-y-2.5">
                <Skeleton v-for="i in 12" :key="i" class="h-3.5" :style="{ width: `${60 + ((i * 37) % 40)}%` }" />
              </div>
              <template v-else-if="content.data.value?.text">
                <TranslatedText :doc-id="id" :text="content.data.value.text" @copy="copyText" />
              </template>
              <EmptyState v-else :icon="FileText" :title="t('document.noText')" />
            </div>
          </TabsContent>
          <TabsContent value="activity" class="min-h-0 flex-1 overflow-y-auto p-4 data-[state=inactive]:hidden">
            <ActivityList :entries="activity.data.value?.items ?? []" :loading="activity.isPending.value" />
          </TabsContent>
          <TabsContent value="related" class="min-h-0 flex-1 overflow-y-auto data-[state=inactive]:hidden">
            <div class="mx-auto max-w-3xl px-4 py-6 md:px-8">
              <RelationsPanel v-if="doc" :doc-id="doc.id" />
            </div>
          </TabsContent>
          <TabsContent value="versions" class="min-h-0 flex-1 overflow-y-auto data-[state=inactive]:hidden">
            <div class="mx-auto max-w-3xl px-4 py-6 md:px-8">
              <VersionsPanel v-if="doc" :doc-id="doc.id" />
            </div>
          </TabsContent>
        </TabsRoot>

        <aside
          v-if="!isMobile"
          class="w-[22rem] shrink-0 overflow-y-auto border-l border-border bg-surface p-5 scrollbar-thin xl:w-96"
          :aria-label="t('document.details')"
        >
          <MetadataPanel v-if="doc" :doc="doc" @delete="remove" />
          <div v-else class="space-y-4">
            <Skeleton v-for="i in 7" :key="i" class="h-8" />
          </div>
        </aside>
      </div>
    </template>
  </div>
</template>
