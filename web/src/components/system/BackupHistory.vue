<script setup lang="ts">
import { BadgeCheck, Download, Play } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { reliability, type BackupRun, type BackupVerifyResult } from '@/api'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import { formatBytes, formatDateTime, formatNumber, formatRelative } from '@/lib/format'
import { notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { rk, useBackups } from '@/queries/reliability'
import SystemCard from './SystemCard.vue'

const { t, locale } = useI18n()
const list = useBackups()
const health = computed(() => list.data.value?.health)
const items = computed(() => list.data.value?.items ?? [])
const running = computed(() => !!list.data.value?.running)
const starting = ref(false)
const verifying = ref<string | null>(null)
const result = ref<BackupVerifyResult | null>(null)
const resultOpen = ref(false)

async function runNow() {
  starting.value = true
  try {
    await reliability.backups.run()
    await queryClient.invalidateQueries({ queryKey: rk.backups })
    await queryClient.invalidateQueries({ queryKey: rk.health })
  } catch (err) {
    notifyError(t('reliability.backupRunFailed'), err)
  } finally {
    starting.value = false
  }
}

async function verify(run: BackupRun) {
  verifying.value = run.id
  try {
    result.value = await reliability.backups.verify(run.id)
    resultOpen.value = true
    await queryClient.invalidateQueries({ queryKey: rk.backups })
  } catch (err) {
    notifyError(t('reliability.verifyFailed'), err)
  } finally {
    verifying.value = null
  }
}

const badge = (s: BackupRun['status']) => (s === 'ok' ? 'success' : s === 'running' ? 'accent' : 'destructive')
</script>

<template>
  <SystemCard :title="t('reliability.historyTitle')" :description="t('reliability.historyBody')">
    <template #actions>
      <Button size="sm" :loading="running || starting" @click="runNow"><Play /> {{ running ? t('reliability.backupRunning') : t('reliability.backupRun') }}</Button>
    </template>

    <p v-if="health" class="mb-3 text-sm" :class="health.overdue ? 'text-warning' : 'text-muted-foreground'" data-testid="backup-health">
      <template v-if="health.lastSuccess">{{ t('reliability.lastSuccess', { when: formatRelative(health.lastSuccess, locale) }) }}</template>
      <template v-else>{{ t('reliability.neverBacked') }}</template>
      <template v-if="health.enabled && health.next"> · {{ t('reliability.nextRun', { when: formatDateTime(health.next, locale) }) }}</template>
    </p>

    <p v-if="!items.length" class="text-sm text-muted-foreground">{{ t('reliability.historyEmpty') }}</p>
    <div v-else class="overflow-x-auto">
      <table class="w-full text-left text-sm">
        <caption class="sr-only">{{ t('reliability.historyTitle') }}</caption>
        <thead class="text-xs text-muted-foreground">
          <tr>
            <th scope="col" class="py-1.5 pr-3 font-medium">{{ t('reliability.colWhen') }}</th>
            <th scope="col" class="py-1.5 pr-3 font-medium">{{ t('reliability.colStatus') }}</th>
            <th scope="col" class="py-1.5 pr-3 text-right font-medium">{{ t('reliability.colSize') }}</th>
            <th scope="col" class="py-1.5 pr-3 font-medium">{{ t('reliability.colTarget') }}</th>
            <th scope="col" class="py-1.5 text-right font-medium"><span class="sr-only">{{ t('reliability.colActions') }}</span></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border">
          <tr v-for="r in items" :key="r.id" class="align-top">
            <td class="py-2 pr-3">
              <span class="tabular">{{ formatDateTime(r.startedAt, locale) }}</span>
              <span class="block text-xs text-muted-foreground">{{ t(r.triggeredBy === 'manual' ? 'reliability.triggerManual' : 'reliability.triggerScheduled') }}</span>
            </td>
            <td class="py-2 pr-3">
              <Badge :variant="badge(r.status)">{{ t(`reliability.status_${r.status}`) }}</Badge>
              <Badge v-if="r.verifiedAt && !r.verifyError" variant="outline" class="ml-1"><BadgeCheck /> {{ t('reliability.verified') }}</Badge>
              <p v-if="r.error" class="mt-1 max-w-xs text-xs text-destructive">{{ r.error }}</p>
              <p v-else-if="r.verifyError" class="mt-1 max-w-xs text-xs text-destructive">{{ r.verifyError }}</p>
            </td>
            <td class="py-2 pr-3 text-right tabular">
              {{ r.status === 'ok' ? formatBytes(r.sizeBytes, locale) : '–' }}
              <span v-if="r.status === 'ok'" class="block text-xs text-muted-foreground">{{ t('reliability.docsCount', { count: formatNumber(r.documents, locale) }) }}</span>
            </td>
            <td class="max-w-40 truncate py-2 pr-3 text-xs text-muted-foreground" :title="r.target">{{ r.target }}</td>
            <td class="py-2 text-right">
              <div v-if="r.status === 'ok'" class="flex justify-end gap-1">
                <Button size="sm" variant="subtle" :loading="verifying === r.id" :disabled="!r.available" @click="verify(r)">{{ t('reliability.verify') }}</Button>
                <Button size="icon-sm" variant="subtle" as="a" :href="reliability.backups.downloadUrl(r.id)" :aria-label="t('reliability.download')" :disabled="!r.available" download>
                  <Download />
                </Button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <Dialog v-model:open="resultOpen" :title="result?.ok ? t('reliability.verifyOkTitle') : t('reliability.verifyBadTitle')" :description="t('reliability.verifyDescription')">
      <div v-if="result" class="space-y-3 text-sm" role="status">
        <p v-if="result.ok" class="text-success">{{ t('reliability.verifyOk') }}</p>
        <p v-else class="text-destructive">{{ result.error }}</p>
        <dl v-if="result.contents" class="grid grid-cols-2 gap-x-4 gap-y-2">
          <dt class="text-muted-foreground">{{ t('reliability.verifyCreated') }}</dt>
          <dd class="tabular">{{ formatDateTime(result.contents.createdAt, locale) }}</dd>
          <dt class="text-muted-foreground">{{ t('reliability.verifyDatabase') }}</dt>
          <dd>{{ result.contents.dialect }} · Crate {{ result.contents.version }}</dd>
          <dt class="text-muted-foreground">{{ t('reliability.verifyDocuments') }}</dt>
          <dd class="tabular">{{ formatNumber(result.contents.documents, locale) }}</dd>
          <dt class="text-muted-foreground">{{ t('reliability.verifyFiles') }}</dt>
          <dd class="tabular">{{ formatNumber(result.contents.files, locale) }} · {{ formatBytes(result.contents.bytes, locale) }}</dd>
          <dt class="text-muted-foreground">{{ t('reliability.verifySecretKey') }}</dt>
          <dd>{{ result.contents.secretKey ? t('common.yes') : t('common.no') }}</dd>
        </dl>
        <p v-if="result.contents?.missing" class="text-warning">{{ t('reliability.verifyMissing', { count: result.contents.missing }) }}</p>
      </div>
    </Dialog>
  </SystemCard>
</template>
