<script setup lang="ts">
import { History } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import type { AuditEntry } from '@/api'
import Badge from '@/components/ui/Badge.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatDateTime } from '@/lib/format'

/** Per-document activity: who viewed, downloaded, shared or reclassified it. */
defineProps<{ entries: AuditEntry[]; loading?: boolean }>()
const { t, locale } = useI18n()
const label = (a: string) => t(`access.audit.actions.${a.replace(/\./g, '_')}`, a)
const detail = (d: AuditEntry['data']) =>
  d
    ? Object.entries(d)
        .filter(([k, v]) => k !== 'title' && v !== '' && v != null)
        .map(([k, v]) => `${k}: ${typeof v === 'object' ? JSON.stringify(v) : v}`)
        .join(' · ')
    : ''
</script>

<template>
  <div class="mx-auto max-w-3xl" data-testid="activity-list">
    <div v-if="loading" class="space-y-2"><Skeleton v-for="i in 5" :key="i" class="h-10" /></div>
    <EmptyState v-else-if="!entries.length" :icon="History" :title="t('access.activity.emptyTitle')" :description="t('access.activity.emptyBody')" />
    <ol v-else class="divide-y divide-border rounded-xl border border-border bg-card">
      <li v-for="e in entries" :key="e.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5 text-sm">
        <Badge variant="neutral">{{ label(e.action) }}</Badge>
        <span class="font-medium">{{ e.userName || t('access.activity.system') }}</span>
        <span class="min-w-0 flex-1 truncate text-xs text-muted-foreground">{{ detail(e.data) }}</span>
        <time class="text-xs text-muted-foreground tabular" :datetime="e.createdAt">{{ formatDateTime(e.createdAt, locale) }}</time>
      </li>
    </ol>
  </div>
</template>
