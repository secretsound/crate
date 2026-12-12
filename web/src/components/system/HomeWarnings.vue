<script setup lang="ts">
import { AlertTriangle, ArrowUpRight, DatabaseBackup, ShieldAlert, X } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { reliability } from '@/api'
import Button from '@/components/ui/Button.vue'
import { formatRelative } from '@/lib/format'
import { queryClient } from '@/queries'
import { rk, useSystemHealth } from '@/queries/reliability'

/** Reliability warnings on the home page. Administrators only: the parent decides. */
const { t, locale } = useI18n()
const health = useSystemHealth()
const hidden = ref(false)

const backup = computed(() => health.data.value?.backup)
const integrity = computed(() => health.data.value?.integrity)
const update = computed(() => health.data.value?.update)

const backupWarning = computed(() => {
  const b = backup.value
  if (!b) return null
  if (b.lastFailure && b.overdue) return 'failed'
  if (b.never) return 'never'
  if (b.overdue) return 'overdue'
  return null
})
const integrityBad = computed(() => !!integrity.value && integrity.value.problemCount > 0 && integrity.value.status !== 'ok')
const updateNotice = computed(() => !!update.value?.available && update.value.notice && !hidden.value)

async function dismiss() {
  hidden.value = true
  try {
    await reliability.dismissUpdates()
    await queryClient.invalidateQueries({ queryKey: rk.health })
    await queryClient.invalidateQueries({ queryKey: rk.updates })
  } catch {
    hidden.value = false
  }
}
</script>

<template>
  <div v-if="backupWarning || integrityBad || updateNotice" class="mb-6 flex flex-col gap-3" role="region" :aria-label="t('reliability.warningsRegion')" data-testid="home-warnings">
    <div v-if="backupWarning" class="flex items-start gap-3 rounded-xl border border-warning/40 bg-warning-soft p-4" data-testid="warning-backup">
      <DatabaseBackup class="mt-0.5 size-5 shrink-0 text-warning" />
      <div class="min-w-0 flex-1 text-sm">
        <p class="font-medium text-foreground">
          {{ backupWarning === 'never' ? t('reliability.warnBackupNever') : backupWarning === 'failed' ? t('reliability.warnBackupFailed') : t('reliability.warnBackupOverdue') }}
        </p>
        <p class="mt-0.5 text-muted-foreground">
          <template v-if="backup?.lastSuccess">{{ t('reliability.lastSuccess', { when: formatRelative(backup.lastSuccess, locale) }) }} </template>
          {{ backupWarning === 'never' ? t('reliability.warnBackupNeverBody') : t('reliability.warnBackupBody') }}
        </p>
        <RouterLink to="/admin/data" class="mt-2 inline-block font-medium text-primary-text hover:underline">{{ t('reliability.warnBackupAction') }}</RouterLink>
      </div>
    </div>

    <div v-if="integrityBad" class="flex items-start gap-3 rounded-xl border border-destructive/40 bg-destructive-soft p-4" data-testid="warning-integrity">
      <ShieldAlert class="mt-0.5 size-5 shrink-0 text-destructive" />
      <div class="min-w-0 flex-1 text-sm">
        <p class="font-medium text-foreground">{{ t('reliability.warnIntegrity', { count: integrity?.problemCount ?? 0 }) }}</p>
        <p class="mt-0.5 text-muted-foreground">{{ t('reliability.warnIntegrityBody') }}</p>
        <RouterLink to="/admin/system" class="mt-2 inline-block font-medium text-primary-text hover:underline">{{ t('reliability.warnIntegrityAction') }}</RouterLink>
      </div>
    </div>

    <div v-if="updateNotice" class="flex items-start gap-3 rounded-xl border border-border bg-card p-4" data-testid="notice-update">
      <AlertTriangle class="mt-0.5 size-5 shrink-0 text-primary-text" />
      <div class="min-w-0 flex-1 text-sm">
        <p class="font-medium">{{ t('reliability.noticeUpdate', { version: update?.latest }) }}</p>
        <a v-if="update?.url" :href="update.url" target="_blank" rel="noopener noreferrer" class="mt-1 inline-flex items-center gap-0.5 font-medium text-primary-text hover:underline">
          {{ t('reliability.updateNotes') }} <ArrowUpRight class="size-3.5" />
        </a>
      </div>
      <Button size="icon-sm" variant="subtle" :aria-label="t('reliability.dismiss')" @click="dismiss"><X /></Button>
    </div>
  </div>
</template>
