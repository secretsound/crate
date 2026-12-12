<script setup lang="ts">
import { AlertTriangle, CheckCircle2, ShieldCheck } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { reliability, type IntegrityRun, type SystemConfig } from '@/api'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Label from '@/components/ui/Label.vue'
import Progress from '@/components/ui/Progress.vue'
import Switch from '@/components/ui/Switch.vue'
import { formatBytes, formatDateTime, formatRelative } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import { configToWrite, looksLikeCron, scheduleKind } from '@/lib/reliability'
import { queryClient } from '@/queries'
import { rk, useIntegrity } from '@/queries/reliability'
import ScheduleField from './ScheduleField.vue'
import SystemCard from './SystemCard.vue'

const props = defineProps<{ config: SystemConfig }>()
const { t, locale } = useI18n()
const state = useIntegrity()
const latest = computed(() => state.data.value?.latest ?? null)
const progress = computed(() => state.data.value?.progress)
const running = computed(() => !!progress.value?.running)
const starting = ref(false)
const open = ref<IntegrityRun | null>(null)

const enabled = computed({
  get: () => props.config.scrub.enabled,
  set: (v) => save({ enabled: v }),
})
const schedule = ref(props.config.scrub.schedule)
const dirty = computed(() => schedule.value.trim() !== props.config.scrub.schedule)
const scheduleOk = computed(() => scheduleKind(schedule.value) !== 'custom' || looksLikeCron(schedule.value))

async function save(patch: Partial<SystemConfig['scrub']>) {
  try {
    await reliability.saveConfig(configToWrite(props.config, { scrub: { ...props.config.scrub, ...patch } }))
    await queryClient.invalidateQueries({ queryKey: rk.config })
    await queryClient.invalidateQueries({ queryKey: rk.integrity })
    notifySuccess(t('reliability.saved'))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

async function runNow() {
  starting.value = true
  try {
    await reliability.runIntegrity()
    await state.refetch()
  } catch (err) {
    notifyError(t('reliability.integrityRunFailed'), err)
  } finally {
    starting.value = false
  }
}

async function show(run: IntegrityRun) {
  try {
    open.value = await reliability.integrityRun(run.id)
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

const statusBadge = (s: IntegrityRun['status']) => (s === 'ok' ? 'success' : s === 'running' ? 'accent' : 'destructive')
const pct = computed(() => (progress.value?.total ? Math.round((progress.value.checked / progress.value.total) * 100) : 0))
</script>

<template>
  <SystemCard :title="t('reliability.integrityTitle')" :description="t('reliability.integrityBody')">
    <template #actions>
      <Button size="sm" variant="outline" :loading="running || starting" @click="runNow">
        <ShieldCheck /> {{ running ? t('reliability.integrityRunning') : t('reliability.integrityRun') }}
      </Button>
    </template>

    <div v-if="running" class="mb-4" role="status">
      <div class="mb-1 flex justify-between text-xs text-muted-foreground tabular">
        <span>{{ t('reliability.integrityProgress', { done: progress?.checked ?? 0, total: progress?.total ?? 0 }) }}</span>
        <span>{{ pct }} %</span>
      </div>
      <Progress :value="pct / 100" :label="t('reliability.integrityRunning')" />
    </div>

    <div v-if="latest" class="rounded-lg border border-border p-3" data-testid="integrity-last">
      <div class="flex flex-wrap items-center gap-2">
        <component :is="latest.status === 'ok' ? CheckCircle2 : AlertTriangle" :class="latest.status === 'ok' ? 'text-success' : 'text-destructive'" class="size-4" />
        <span class="text-sm font-medium">
          {{ latest.status === 'ok' ? t('reliability.integrityAllGood') : latest.status === 'running' ? t('reliability.integrityRunning') : latest.status === 'error' ? t('reliability.integrityError') : t('reliability.integrityProblems', { count: latest.problemCount }) }}
        </span>
        <Badge :variant="statusBadge(latest.status)">{{ t(`reliability.status_${latest.status}`) }}</Badge>
      </div>
      <p class="mt-1 text-xs text-muted-foreground tabular">
        {{ t('reliability.integritySummary', { when: formatRelative(latest.finishedAt ?? latest.startedAt, locale), files: latest.filesChecked, size: formatBytes(latest.bytesChecked, locale) }) }}
        · {{ t(latest.triggeredBy === 'manual' ? 'reliability.triggerManual' : 'reliability.triggerScheduled') }}
      </p>
      <p v-if="latest.error" class="mt-1 text-xs text-destructive">{{ latest.error }}</p>
      <ul v-if="latest.problemCount" class="mt-3 divide-y divide-border text-sm">
        <li v-for="(p, i) in latest.problems.slice(0, 5)" :key="i" class="flex items-start gap-2 py-1.5">
          <Badge variant="destructive">{{ t(`reliability.problem_${p.kind}`) }}</Badge>
          <span class="min-w-0 flex-1">
            <RouterLink v-if="p.documentId" :to="`/documents/${p.documentId}`" class="truncate font-medium hover:underline">{{ p.title || p.key }}</RouterLink>
            <span v-else class="font-medium">{{ p.key }}</span>
            <span class="block truncate text-xs text-muted-foreground">{{ t(`reliability.file_${p.file}`) }} · {{ p.detail }}</span>
          </span>
        </li>
      </ul>
      <Button v-if="latest.problemCount > 5" variant="link" size="sm" class="mt-1 px-0" @click="show(latest)">
        {{ t('reliability.integrityShowAll', { count: latest.problemCount }) }}
      </Button>
    </div>
    <p v-else class="text-sm text-muted-foreground">{{ t('reliability.integrityNever') }}</p>

    <div class="mt-5 grid gap-4 border-t border-border pt-4 sm:grid-cols-2">
      <div class="flex items-center justify-between gap-3 sm:col-span-2">
        <div class="min-w-0">
          <Label for="scrub-enabled">{{ t('reliability.integrityScheduled') }}</Label>
          <p v-if="config.scrub.enabled && state.data.value?.next" class="text-xs text-muted-foreground">
            {{ t('reliability.nextRun', { when: formatDateTime(state.data.value.next, locale) }) }}
          </p>
        </div>
        <Switch id="scrub-enabled" v-model="enabled" />
      </div>
      <div class="flex flex-wrap items-end gap-3 sm:col-span-2">
        <ScheduleField v-model="schedule" />
        <Button size="sm" variant="outline" :disabled="!dirty || !scheduleOk" @click="save({ schedule: schedule.trim() })">{{ t('common.save') }}</Button>
      </div>
      <p class="text-xs text-muted-foreground sm:col-span-2">{{ t('reliability.integrityHint') }}</p>
    </div>

    <div v-if="open" class="mt-4 rounded-lg border border-border p-3" role="region" :aria-label="t('reliability.integrityAllProblems')">
      <div class="mb-2 flex items-center justify-between">
        <h3 class="text-sm font-medium">{{ t('reliability.integrityAllProblems') }}</h3>
        <Button size="sm" variant="subtle" @click="open = null">{{ t('common.close') }}</Button>
      </div>
      <ul class="max-h-72 divide-y divide-border overflow-auto text-sm">
        <li v-for="(p, i) in open.problems" :key="i" class="py-1.5">
          <span class="font-medium">{{ p.title || p.key }}</span>
          <span class="block text-xs text-muted-foreground">{{ t(`reliability.problem_${p.kind}`) }} · {{ t(`reliability.file_${p.file}`) }} · {{ p.key }}</span>
        </li>
      </ul>
    </div>
  </SystemCard>
</template>
