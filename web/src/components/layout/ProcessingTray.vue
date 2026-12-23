<script setup lang="ts">
import { PopoverRoot, PopoverTrigger } from 'reka-ui'
import { AlertCircle, CheckCircle2, Clock, Copy, FileUp, Layers } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import PopoverContent from '@/components/ui/PopoverContent.vue'
import Progress from '@/components/ui/Progress.vue'
import Spinner from '@/components/ui/Spinner.vue'
import Tip from '@/components/ui/Tip.vue'
import Button from '@/components/ui/Button.vue'
import { ACTIVE_STAGES, useUploads, type TrayItem } from '@/stores/uploads'
import { formatBytes } from '@/lib/format'

const { t } = useI18n()
const uploads = useUploads()

const activeCount = computed(() => uploads.active.length)
const queueWaiting = computed(() => uploads.items.filter((item) => item.queueId && item.stage === 'waiting').length)
const queueFailed = computed(() => uploads.items.filter((item) => item.queueId && item.stage === 'failed').length)
const attentionCount = computed(
  () => uploads.items.filter((item) => ACTIVE_STAGES.includes(item.stage) || (item.queueId && item.stage === 'failed')).length,
)
const queueSummary = computed(() => {
  const waiting = queueWaiting.value
  const failed = queueFailed.value
  if (waiting && failed) return t('upload.queueSummary', { waiting, failed })
  if (waiting) return t('upload.waitingCount', { count: waiting }, waiting)
  if (failed) return t('upload.failedCount', { count: failed }, failed)
  return ''
})
const triggerLabel = computed(() => {
  if (queueSummary.value) return queueSummary.value
  if (activeCount.value) return t('upload.processing', { count: activeCount.value })
  return t('upload.trayTitle')
})

function retry(item: TrayItem) {
  if (item.queueId) void uploads.retryQueued(item.queueId)
}

function discard(item: TrayItem) {
  if (item.queueId) void uploads.discardQueued(item.queueId)
}

function stageTone(item: TrayItem) {
  if (item.stage === 'failed') return 'destructive' as const
  if (item.stage === 'done' || item.stage === 'duplicate') return 'success' as const
  return 'primary' as const
}

function isActive(item: TrayItem) {
  return ACTIVE_STAGES.includes(item.stage)
}

/** Ring progress for the trigger button. */
const ring = computed(() => {
  const p = uploads.overallProgress
  if (p === null) return null
  const c = 2 * Math.PI * 8
  return { dash: c, offset: c * (1 - Math.max(0.05, p)) }
})
</script>

<template>
  <PopoverRoot v-model:open="uploads.trayOpen">
    <Tip :content="t('upload.trayTitle')">
      <PopoverTrigger
        class="relative inline-flex size-9 items-center justify-center rounded-lg text-muted-foreground outline-none hover:bg-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
        data-testid="upload-tray"
        :aria-label="triggerLabel"
      >
        <svg v-if="ring" class="absolute size-6 -rotate-90" viewBox="0 0 20 20" aria-hidden="true">
          <circle cx="10" cy="10" r="8" fill="none" stroke="var(--color-border-strong)" stroke-width="2" />
          <circle
            cx="10"
            cy="10"
            r="8"
            fill="none"
            stroke="var(--color-primary)"
            stroke-width="2"
            stroke-linecap="round"
            :stroke-dasharray="ring.dash"
            :stroke-dashoffset="ring.offset"
            class="transition-[stroke-dashoffset] duration-200"
          />
        </svg>
        <Layers v-if="!attentionCount" class="size-[18px]" />
        <span v-else class="text-[10px] font-semibold tabular text-foreground">{{ attentionCount }}</span>
      </PopoverTrigger>
    </Tip>
    <PopoverContent align="end" class="w-[22rem] p-0">
      <div class="flex min-h-11 items-center justify-between gap-3 border-b border-border px-3 py-2">
        <div class="min-w-0">
          <h2 class="text-sm font-semibold">{{ t('upload.trayTitle') }}</h2>
          <p v-if="queueSummary" class="truncate text-[11px] text-muted-foreground">{{ queueSummary }}</p>
        </div>
        <Button v-if="uploads.hasFinished" variant="subtle" size="sm" class="h-7 px-2" @click="uploads.clearFinished()">
          {{ t('upload.clearFinished') }}
        </Button>
      </div>
      <div v-if="!uploads.items.length" class="px-6 py-8 text-center">
        <FileUp class="mx-auto mb-2 size-5 text-muted-foreground" />
        <p class="text-sm font-medium">{{ t('upload.trayEmpty') }}</p>
        <p class="mt-1 text-xs text-muted-foreground">{{ t('upload.trayEmptyBody') }}</p>
      </div>
      <ul v-else class="max-h-96 overflow-y-auto py-1 scrollbar-thin" aria-live="polite">
        <li
          v-for="item in uploads.items"
          :key="item.key"
          class="flex items-start gap-3 px-3 py-2.5"
          :data-stage="item.stage"
        >
          <div class="mt-0.5 shrink-0">
            <Clock v-if="item.stage === 'waiting'" class="size-4 text-muted-foreground" />
            <Spinner v-else-if="isActive(item)" class="size-4 text-primary-text" />
            <CheckCircle2 v-else-if="item.stage === 'done'" class="size-4 text-success" />
            <Copy v-else-if="item.stage === 'duplicate'" class="size-4 text-muted-foreground" />
            <AlertCircle v-else class="size-4 text-destructive" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="flex items-baseline justify-between gap-2">
              <span class="truncate text-[13px] font-medium" :title="item.filename">{{ item.filename }}</span>
              <RouterLink
                v-if="item.documentId && (item.stage === 'done' || item.stage === 'duplicate')"
                :to="`/documents/${item.documentId}`"
                class="shrink-0 text-xs font-medium text-primary-text hover:underline"
                @click="uploads.trayOpen = false"
                >{{ t('upload.viewDocument') }}</RouterLink
              >
            </div>
            <div class="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
              <span>{{ t(`stages.${item.stage}`) }}</span>
              <span v-if="item.size && (item.stage === 'uploading' || item.stage === 'sending')">· {{ formatBytes(item.size * item.progress) }} / {{ formatBytes(item.size) }}</span>
            </div>
            <p v-if="item.error" class="mt-1 text-xs text-destructive">{{ item.error }}</p>
            <div v-if="item.queueId && item.stage !== 'sending'" class="mt-2 flex flex-wrap gap-2">
              <Button
                v-if="item.stage === 'waiting' || item.stage === 'failed'"
                size="sm"
                variant="outline"
                class="h-11 px-3"
                :aria-label="item.stage === 'failed' ? t('upload.retryNamed', { name: item.filename }) : t('upload.sendNowNamed', { name: item.filename })"
                @click="retry(item)"
              >
                {{ item.stage === 'failed' ? t('common.retry') : t('upload.sendNow') }}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                class="h-11 px-3"
                :aria-label="t('upload.discardNamed', { name: item.filename })"
                @click="discard(item)"
              >
                {{ t('upload.discard') }}
              </Button>
            </div>
            <Progress
              v-if="isActive(item) && item.stage !== 'waiting'"
              class="mt-2"
              :value="item.stage === 'queued' ? null : item.progress"
              :tone="stageTone(item)"
              :label="item.filename"
            />
          </div>
        </li>
      </ul>
    </PopoverContent>
  </PopoverRoot>
</template>
