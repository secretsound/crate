<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Badge from '@/components/ui/Badge.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatBytes, formatNumber } from '@/lib/format'
import { memoryShare } from '@/lib/reliability'
import { useSystemResources } from '@/queries/reliability'
import SystemCard from './SystemCard.vue'

const { t, locale } = useI18n()
const res = useSystemResources()
const d = computed(() => res.data.value)

const memory = computed(() => {
  const r = d.value?.resources
  if (!r) return null
  return memoryShare(r.rssBytes, r.hasCgroup ? r.cgroupLimitBytes : 0, r.hasHost ? r.memTotalBytes : 0)
})
const diskUsed = computed(() => {
  const disk = d.value?.disk
  if (!disk?.known || !disk.totalBytes) return null
  return 1 - (disk.freeBytes ?? 0) / disk.totalBytes
})
const bytes = (n: number) => formatBytes(n, locale.value)

const rows = computed(() => {
  const x = d.value
  if (!x) return []
  const r = x.resources
  const out: { label: string; value: string; hint?: string }[] = []
  out.push({
    label: t('reliability.resMemory'),
    value: r.hasProcess ? bytes(r.rssBytes) : bytes(r.sysBytes),
    hint:
      memory.value !== null
        ? t('reliability.resMemoryOf', { percent: Math.round(memory.value * 100), total: bytes(r.hasCgroup && r.cgroupLimitBytes ? r.cgroupLimitBytes : r.memTotalBytes) })
        : t('reliability.resMemoryRuntime', { heap: bytes(r.heapBytes) }),
  })
  out.push({
    label: t('reliability.resCpu'),
    value: r.hasProcess ? `${r.cpuPercent.toFixed(r.cpuPercent >= 10 ? 0 : 1)} %` : t('reliability.unknown'),
    hint: r.hasHost ? t('reliability.resLoad', { load: r.load1.toFixed(2), cpus: r.numCpu }) : t('reliability.resCpus', { cpus: r.numCpu }),
  })
  out.push({
    label: t('reliability.resQueue'),
    value: t('settings.queueDetail', x.jobs),
  })
  out.push({ label: t('reliability.resStorage'), value: bytes(x.storageBytes), hint: t('reliability.resDocuments', { count: formatNumber(x.documents, locale.value) }) })
  out.push({ label: t('reliability.resDatabase'), value: bytes(x.databaseBytes) })
  if (x.disk.known) {
    out.push({
      label: t('reliability.resDisk'),
      value: t('reliability.resDiskFree', { free: bytes(x.disk.freeBytes ?? 0) }),
      hint: t('reliability.resDiskOf', { total: bytes(x.disk.totalBytes ?? 0) }),
    })
  }
  out.push({ label: t('reliability.resWorkers'), value: String(x.workers), hint: t('reliability.resSlots', { count: x.heavyTaskSlots }) })
  return out
})
</script>

<template>
  <SystemCard :title="t('reliability.resTitle')" :description="t('reliability.resBody')">
    <template #actions>
      <Badge v-if="d?.lowResource" variant="accent">{{ t('reliability.lowResourceOn') }}</Badge>
    </template>
    <dl v-if="d" class="grid gap-x-6 gap-y-3 sm:grid-cols-2" data-testid="resource-stats">
      <div v-for="row in rows" :key="row.label" class="min-w-0">
        <dt class="text-xs text-muted-foreground">{{ row.label }}</dt>
        <dd class="mt-0.5 text-sm font-medium tabular">{{ row.value }}</dd>
        <p v-if="row.hint" class="text-xs text-muted-foreground tabular">{{ row.hint }}</p>
      </div>
    </dl>
    <div v-else class="grid gap-3 sm:grid-cols-2"><Skeleton v-for="i in 6" :key="i" class="h-10" /></div>

    <div v-if="memory !== null || diskUsed !== null" class="mt-4 grid gap-3 sm:grid-cols-2">
      <div v-if="memory !== null">
        <div class="h-1.5 overflow-hidden rounded-full bg-muted" role="img" :aria-label="t('reliability.resMemory')">
          <div class="h-full rounded-full bg-primary" :style="{ width: `${Math.max(2, memory * 100)}%` }" />
        </div>
      </div>
      <div v-if="diskUsed !== null">
        <div class="h-1.5 overflow-hidden rounded-full bg-muted" role="img" :aria-label="t('reliability.resDisk')">
          <div :class="diskUsed > 0.9 ? 'bg-destructive' : 'bg-primary'" class="h-full rounded-full" :style="{ width: `${Math.max(2, diskUsed * 100)}%` }" />
        </div>
      </div>
    </div>
    <p v-if="d?.lowResource" class="mt-3 text-xs text-muted-foreground">{{ t('reliability.lowResourceBody') }}</p>
  </SystemCard>
</template>
