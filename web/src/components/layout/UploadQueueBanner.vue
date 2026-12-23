<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from '@/components/ui/Button.vue'
import { useUploads, type TrayItem } from '@/stores/uploads'

const { t } = useI18n()
const uploads = useUploads()

/** Files still on this device. Rendered in the shell so the list works while offline. */
const queued = computed(() =>
  uploads.items.filter((item) => item.queueId && (item.stage === 'waiting' || item.stage === 'sending' || item.stage === 'failed')),
)
const waiting = computed(() => queued.value.filter((item) => item.stage === 'waiting').length)
const failed = computed(() => queued.value.filter((item) => item.stage === 'failed').length)
const summary = computed(() => {
  if (waiting.value && failed.value) return t('upload.queueSummary', { waiting: waiting.value, failed: failed.value })
  if (waiting.value) return t('upload.waitingCount', { count: waiting.value }, waiting.value)
  if (failed.value) return t('upload.failedCount', { count: failed.value }, failed.value)
  if (queued.value.length) return t('upload.sendingCount', { count: queued.value.length }, queued.value.length)
  return ''
})

function retry(item: TrayItem) {
  if (item.queueId) void uploads.retryQueued(item.queueId)
}

function discard(item: TrayItem) {
  if (item.queueId) void uploads.discardQueued(item.queueId)
}
</script>

<template>
  <section v-if="queued.length" data-testid="upload-queue" class="border-b border-border bg-muted/50 px-3 py-2" aria-live="polite">
    <p class="text-xs font-medium text-muted-foreground">{{ summary }}</p>
    <ul class="mt-1 max-h-40 overflow-y-auto">
      <li
        v-for="item in queued"
        :key="item.key"
        class="flex min-h-11 items-center gap-2 py-1"
        data-testid="upload-queue-item"
        :data-stage="item.stage"
      >
        <span class="min-w-0 flex-1 truncate text-sm" :title="item.filename">{{ item.filename }}</span>
        <span class="shrink-0 text-xs text-muted-foreground">{{ t(`stages.${item.stage}`) }}</span>
        <Button
          v-if="item.stage !== 'sending'"
          size="sm"
          variant="outline"
          class="h-11 px-3"
          :aria-label="item.stage === 'failed' ? t('upload.retryNamed', { name: item.filename }) : t('upload.sendNowNamed', { name: item.filename })"
          @click="retry(item)"
        >
          {{ item.stage === 'failed' ? t('common.retry') : t('upload.sendNow') }}
        </Button>
        <Button
          v-if="item.stage !== 'sending'"
          size="sm"
          variant="ghost"
          class="h-11 px-3"
          :aria-label="t('upload.discardNamed', { name: item.filename })"
          @click="discard(item)"
        >
          {{ t('upload.discard') }}
        </Button>
      </li>
    </ul>
  </section>
</template>
