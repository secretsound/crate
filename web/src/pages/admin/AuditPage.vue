<script setup lang="ts">
import { ChevronLeft, ChevronRight, Download, ScrollText } from '@lucide/vue'
import { useQuery } from '@tanstack/vue-query'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import * as api from '@/api'
import { audit } from '@/api'
import PageHeader from '@/components/common/PageHeader.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatDateTime } from '@/lib/format'
import { errorMessage, notifySuccess } from '@/lib/notify'
import { qk } from '@/queries'
import { useAuditActions, useAuditLog } from '@/queries/access'

/** Admin > Audit log: every recorded view, download, share and permission change. */
const { t, locale } = useI18n()
const PAGE = 50
const users = useQuery({ queryKey: qk.users, queryFn: api.users.list, staleTime: 60_000 })
const actions = useAuditActions()

const filters = ref({ userId: '', action: '', from: '', to: '', documentId: '' })
const page = ref(0)
watch(filters, () => (page.value = 0), { deep: true })

const query = computed(() => ({
  userId: filters.value.userId || undefined,
  action: filters.value.action || undefined,
  documentId: filters.value.documentId.trim() || undefined,
  from: filters.value.from || undefined,
  to: filters.value.to || undefined,
  limit: PAGE,
  offset: page.value * PAGE,
}))
const log = useAuditLog(query)
const items = computed(() => log.data.value?.items ?? [])
const total = computed(() => log.data.value?.total ?? 0)
const pages = computed(() => Math.max(1, Math.ceil(total.value / PAGE)))
// Retention: how long entries are kept (0 keeps everything).
const settings = useQuery({ queryKey: ['settings'], queryFn: api.system.settings, staleTime: 60_000 })
const retention = ref<number | null>(null)
watch(
  () => settings.data.value,
  (v) => {
    if (v && retention.value === null) retention.value = typeof v.auditRetentionDays === 'number' ? v.auditRetentionDays : 365
  },
  { immediate: true },
)
async function saveRetention() {
  const days = Math.max(0, Math.floor(Number(retention.value) || 0))
  retention.value = days
  try {
    await api.system.updateSettings({ auditRetentionDays: days })
    notifySuccess(t('access.audit.retentionSaved'))
  } catch (err) {
    error.value = errorMessage(err)
  }
}
const error = ref('')
const csvHref = computed(() => audit.csvUrl(query.value))

const actionLabel = (a: string) => t(`access.audit.actions.${a.replace(/\./g, '_')}`, a)
function tone(a: string): 'destructive' | 'warning' | 'accent' | 'neutral' {
  if (/delete|revoke|fail|denied/.test(a)) return 'destructive'
  if (/sensitiv|permission|share|guest/.test(a)) return 'warning'
  if (/download|view/.test(a)) return 'accent'
  return 'neutral'
}
const detail = (d: Record<string, unknown> | null) =>
  d
    ? Object.entries(d)
        .filter(([, v]) => v !== '' && v != null)
        .map(([k, v]) => `${k}: ${typeof v === 'object' ? JSON.stringify(v) : v}`)
        .join(' · ')
    : ''
</script>

<template>
  <div class="mx-auto w-full max-w-6xl px-4 py-6 md:px-8 md:py-8" data-testid="audit-page">
    <PageHeader :title="t('access.audit.title')" :subtitle="t('access.audit.subtitle')">
      <Button variant="outline" as="a" :href="csvHref" download data-testid="audit-csv"><Download /> {{ t('access.audit.exportCsv') }}</Button>
    </PageHeader>

    <div v-if="retention !== null" class="mb-3 flex flex-wrap items-center gap-2 text-sm text-muted-foreground" data-testid="audit-retention">
      <Label for="audit-retention">{{ t('access.audit.retention') }}</Label>
      <Input id="audit-retention" v-model.number="retention" type="number" min="0" class="h-8 w-24" @change="saveRetention" />
      <span>{{ t('access.audit.retentionHint') }}</span>
      <span v-if="error" role="alert" class="text-destructive">{{ error }}</span>
    </div>

    <form class="mb-4 grid gap-3 rounded-xl border border-border bg-card p-3 sm:grid-cols-2 lg:grid-cols-5" @submit.prevent>
      <div class="grid gap-1">
        <Label for="audit-user">{{ t('access.audit.user') }}</Label>
        <select id="audit-user" v-model="filters.userId" class="h-9 rounded-lg border border-input bg-background px-2 text-sm" data-testid="audit-user">
          <option value="">{{ t('access.audit.anyUser') }}</option>
          <option v-for="u in users.data.value?.items ?? []" :key="u.id" :value="u.id">{{ u.displayName || u.username }}</option>
        </select>
      </div>
      <div class="grid gap-1">
        <Label for="audit-action">{{ t('access.audit.action') }}</Label>
        <select id="audit-action" v-model="filters.action" class="h-9 rounded-lg border border-input bg-background px-2 text-sm" data-testid="audit-action">
          <option value="">{{ t('access.audit.anyAction') }}</option>
          <option v-for="a in actions.data.value ?? []" :key="a" :value="a">{{ actionLabel(a) }}</option>
        </select>
      </div>
      <div class="grid gap-1">
        <Label for="audit-from">{{ t('access.audit.from') }}</Label>
        <Input id="audit-from" v-model="filters.from" type="date" />
      </div>
      <div class="grid gap-1">
        <Label for="audit-to">{{ t('access.audit.to') }}</Label>
        <Input id="audit-to" v-model="filters.to" type="date" />
      </div>
      <div class="grid gap-1">
        <Label for="audit-doc">{{ t('access.audit.documentId') }}</Label>
        <Input id="audit-doc" v-model="filters.documentId" placeholder="doc_…" class="font-mono text-xs" />
      </div>
    </form>

    <div v-if="log.isPending.value" class="space-y-2"><Skeleton v-for="i in 8" :key="i" class="h-9" /></div>
    <EmptyState v-else-if="!items.length" :icon="ScrollText" :title="t('access.audit.emptyTitle')" :description="t('access.audit.emptyBody')" />
    <div v-else class="overflow-x-auto rounded-xl border border-border bg-card">
      <table class="w-full text-left text-sm" data-testid="audit-table">
        <thead class="bg-muted/40 text-xs text-muted-foreground">
          <tr>
            <th class="px-3 py-2 font-medium">{{ t('access.audit.time') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('access.audit.user') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('access.audit.action') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('access.audit.details') }}</th>
            <th class="px-3 py-2 font-medium max-md:hidden">IP</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="e in items" :key="e.id" class="border-t border-border align-top">
            <td class="whitespace-nowrap px-3 py-2 text-xs tabular">{{ formatDateTime(e.createdAt, locale) }}</td>
            <td class="px-3 py-2">{{ e.userName || '—' }}</td>
            <td class="px-3 py-2"><Badge :variant="tone(e.action)">{{ actionLabel(e.action) }}</Badge></td>
            <td class="max-w-[28rem] px-3 py-2 text-xs text-muted-foreground">
              <RouterLink v-if="e.documentId" :to="{ name: 'document', params: { id: e.documentId } }" class="text-foreground hover:underline">
                {{ (e.data?.title as string) || e.documentId }}
              </RouterLink>
              <span class="block truncate" :title="detail(e.data)">{{ detail(e.data) }}</span>
            </td>
            <td class="px-3 py-2 font-mono text-xs text-muted-foreground max-md:hidden" :title="e.userAgent">{{ e.ip }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-if="total > PAGE" class="mt-3 flex items-center justify-end gap-2 text-sm text-muted-foreground">
      <span>{{ t('access.audit.pageOf', { page: page + 1, pages, total }) }}</span>
      <Button variant="outline" size="icon" :disabled="page === 0" :aria-label="t('access.audit.previous')" @click="page--"><ChevronLeft /></Button>
      <Button variant="outline" size="icon" :disabled="page + 1 >= pages" :aria-label="t('access.audit.next')" @click="page++"><ChevronRight /></Button>
    </div>
  </div>
</template>
