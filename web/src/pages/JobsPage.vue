<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import { notify, notifyError } from '@/lib/notify'
import { formatDateTime } from '@/lib/format'
import { queryClient } from '@/queries'
import { qk } from '@/queries/keys'
import { ListTodo } from '@lucide/vue'

const { t, locale } = useI18n()
const status = ref('')
const checking = ref(false)
const jobs = useQuery({
  queryKey: computed(() => [...qk.jobs, status.value]),
  queryFn: () => api.jobs.list({ status: status.value || undefined, limit: 100 }),
})

async function refresh() {
  await queryClient.invalidateQueries({ queryKey: qk.jobs })
}

async function checkStuck() {
  checking.value = true
  try {
    const res = await api.jobs.recover()
    notify(t('jobs.requeued', { count: res.requeued }, res.requeued))
    await refresh()
    await queryClient.invalidateQueries({ queryKey: qk.documents })
    await queryClient.invalidateQueries({ queryKey: qk.stats })
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  } finally {
    checking.value = false
  }
}

async function retry(id: string) {
  try {
    await api.jobs.retry(id)
    notify(t('jobs.retried'))
    await refresh()
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

async function remove(id: string) {
  try {
    await api.jobs.remove(id)
    notify(t('jobs.deleted'))
    await refresh()
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

async function priority(id: string, raw: string) {
  const n = Number(raw)
  if (!Number.isInteger(n)) return
  try {
    await api.jobs.setPriority(id, n)
    await refresh()
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-5xl px-4 py-6 md:px-8">
    <PageHeader :title="t('jobs.title')" :subtitle="t('jobs.subtitle')">
      <Button variant="outline" :loading="checking" data-testid="check-stuck" @click="checkStuck">{{ t('jobs.checkStuck') }}</Button>
      <select v-model="status" class="h-9 rounded-lg border border-input bg-background px-2 text-sm" :aria-label="t('jobs.status')">
        <option value="">{{ t('jobs.anyStatus') }}</option>
        <option value="failed">{{ t('jobs.failed') }}</option>
        <option value="pending">{{ t('jobs.pending') }}</option>
        <option value="running">{{ t('jobs.running') }}</option>
        <option value="done">{{ t('jobs.done') }}</option>
      </select>
    </PageHeader>
    <EmptyState v-if="jobs.isSuccess.value && !jobs.data.value?.items.length" :icon="ListTodo" :title="t('jobs.empty')" />
    <div v-else class="overflow-x-auto rounded-xl border border-border bg-card">
      <table class="w-full text-left text-sm">
        <thead class="text-xs text-muted-foreground">
          <tr class="border-b border-border">
            <th class="px-3 py-2 font-medium">{{ t('jobs.type') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('jobs.status') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('jobs.document') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('jobs.attempts') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('jobs.priority') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('jobs.updated') }}</th>
            <th class="px-3 py-2" />
          </tr>
        </thead>
        <tbody>
          <tr v-for="job in jobs.data.value?.items" :key="job.id" class="border-b border-border last:border-0">
            <td class="px-3 py-2 font-mono text-xs">{{ job.type }}</td>
            <td class="px-3 py-2">{{ t(`jobs.${job.status}`) }}</td>
            <td class="max-w-48 truncate px-3 py-2">
              <RouterLink v-if="job.documentId" :to="`/documents/${job.documentId}`" class="hover:underline">
                {{ job.documentTitle || job.documentId }}
              </RouterLink>
            </td>
            <td class="px-3 py-2 tabular">{{ job.attempts }}/{{ job.maxAttempts }}</td>
            <td class="px-3 py-2">
              <Input
                :model-value="String(job.priority)"
                type="number"
                class="h-8 w-20"
                :aria-label="t('jobs.priority')"
                @change="priority(job.id, ($event.target as HTMLInputElement).value)"
              />
            </td>
            <td class="px-3 py-2 text-xs text-muted-foreground">{{ formatDateTime(job.updatedAt, locale) }}</td>
            <td class="px-3 py-2 text-right">
              <div class="flex justify-end gap-1">
                <p v-if="job.lastError" class="max-w-40 truncate text-xs text-destructive" :title="job.lastError">{{ job.lastError }}</p>
                <Button v-if="job.status !== 'running'" variant="ghost" size="sm" @click="retry(job.id)">{{ t('jobs.retry') }}</Button>
                <Button v-if="job.status !== 'running'" variant="ghost" size="sm" @click="remove(job.id)">{{ t('common.delete') }}</Button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
