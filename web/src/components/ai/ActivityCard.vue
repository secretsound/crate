<script setup lang="ts">
import { Activity, FlaskConical, RefreshCw } from '@lucide/vue'
import { useMutation, useQuery } from '@tanstack/vue-query'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { documents } from '@/api'
import { ai, type MatchItem, type MatchReport, type RerunScope } from '@/api/ai'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import { notify, notifyError } from '@/lib/notify'

defineProps<{ active: boolean }>()
const { t } = useI18n()

const activity = useQuery({ queryKey: ['ai-activity'], queryFn: () => ai.activity(7), refetchOnWindowFocus: true })
const stats = computed(() => [
  { key: 'autoApplied', value: activity.data.value?.autoApplied ?? 0 },
  { key: 'suggested', value: activity.data.value?.suggested ?? 0 },
  { key: 'new', value: activity.data.value?.new ?? 0 },
  { key: 'accepted', value: activity.data.value?.accepted ?? 0 },
  { key: 'dismissed', value: activity.data.value?.dismissed ?? 0 },
])

// --- re-run ---
const confirmOpen = ref(false)
const scope = ref<RerunScope>('unlabeled')
const rerun = useMutation({
  mutationFn: () => ai.rerunMatching(scope.value),
  onSuccess: (res) => {
    confirmOpen.value = false
    notify(t('ai.activity.queued', { count: res.queued }, res.queued))
    void activity.refetch()
  },
  onError: (err) => notifyError(t('common.somethingWrong'), err),
})

// --- dry run ---
const docs = useQuery({
  queryKey: ['ai-preview-docs'],
  queryFn: () => documents.list({ status: 'ready', limit: 50, sort: '-createdAt' }),
  staleTime: 60_000,
})
const docId = ref('')
const report = ref<MatchReport | null>(null)
const preview = useMutation({
  mutationFn: () => ai.previewMatching(docId.value),
  onSuccess: (r) => (report.value = r),
  onError: (err) => notifyError(t('ai.activity.previewFailed'), err),
})
function runPreview() {
  report.value = null
  preview.mutate()
}

const grouped = computed(() => {
  const out = new Map<string, MatchItem[]>()
  for (const it of report.value?.items ?? []) out.set(it.target, [...(out.get(it.target) ?? []), it])
  return [...out.entries()]
})
const actionVariant = { applied: 'success', suggested: 'accent', new: 'warning', below: 'neutral' } as const
const pct = (n: number) => `${Math.round(n * 100)}%`
const selectClass =
  'h-9 min-w-0 flex-1 rounded-lg border border-input bg-background px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20'
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="ai-activity-title" data-testid="ai-activity">
    <div class="flex items-start gap-3">
      <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><Activity class="size-4" /></div>
      <div class="min-w-0 flex-1">
        <h2 id="ai-activity-title" class="text-[15px] font-semibold tracking-tight">{{ t('ai.activity.title') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ t('ai.activity.body', { days: activity.data.value?.days ?? 7 }) }}</p>
      </div>
      <Button size="sm" variant="outline" :disabled="!active" data-testid="ai-rerun" @click="confirmOpen = true"><RefreshCw class="size-3.5" />{{ t('ai.activity.rerun') }}</Button>
    </div>

    <dl class="mt-4 grid grid-cols-2 gap-2 sm:grid-cols-5">
      <div v-for="s in stats" :key="s.key" class="rounded-lg border border-border bg-muted/40 px-3 py-2">
        <dt class="text-[11px] text-muted-foreground">{{ t(`ai.activity.${s.key}`) }}</dt>
        <dd class="text-xl font-semibold tabular-nums" :data-testid="`ai-activity-${s.key}`">{{ s.value }}</dd>
      </div>
    </dl>
    <p v-if="!active" class="mt-3 text-xs text-muted-foreground">{{ t('ai.activity.inactive') }}</p>

    <!-- Dry run -->
    <div class="mt-6 border-t border-border pt-5">
      <h3 class="flex items-center gap-2 text-sm font-medium"><FlaskConical class="size-4 text-muted-foreground" />{{ t('ai.activity.testTitle') }}</h3>
      <p class="mt-0.5 text-xs text-muted-foreground">{{ t('ai.activity.testBody') }}</p>
      <div class="mt-3 flex flex-col gap-2 sm:flex-row">
        <select v-model="docId" :aria-label="t('ai.activity.pickDocument')" :class="selectClass" data-testid="ai-preview-doc">
          <option value="" disabled>{{ t('ai.activity.pickDocument') }}</option>
          <option v-for="d in docs.data.value?.items ?? []" :key="d.id" :value="d.id">{{ d.title }}</option>
        </select>
        <Button variant="outline" :disabled="!docId || !active" :loading="preview.isPending.value" data-testid="ai-preview-run" @click="runPreview">{{ t('ai.activity.runTest') }}</Button>
      </div>

      <div v-if="report" class="mt-4 grid gap-3" data-testid="ai-preview-result" aria-live="polite">
        <p v-if="report.skipped" class="text-sm text-muted-foreground">{{ report.skipped }}</p>
        <p v-else-if="!report.items.length" class="text-sm text-muted-foreground">{{ t('ai.activity.nothingMatched') }}</p>
        <div v-for="[target, list] in grouped" :key="target">
          <div class="mb-1 text-xs font-medium text-muted-foreground">{{ t(`ai.matching.target.${target}s`) }}</div>
          <ul class="grid gap-1">
            <li v-for="it in list" :key="`${it.target}-${it.optionId ?? it.name}`" class="flex items-center gap-2 rounded-lg border border-border px-2.5 py-1.5 text-sm">
              <span class="min-w-0 flex-1 truncate">{{ it.name }}</span>
              <span class="shrink-0 text-xs tabular-nums text-muted-foreground">{{ pct(it.score) }}</span>
              <Badge :variant="actionVariant[it.action] ?? 'neutral'" class="shrink-0">{{ t(`ai.activity.action.${it.action}`) }}</Badge>
              <Badge variant="outline" class="hidden shrink-0 sm:inline-flex">{{ t(it.source === 'llm' ? 'ai.chip.ai' : 'ai.chip.matched') }}</Badge>
            </li>
          </ul>
        </div>
        <ul v-if="report.notes?.length" class="list-disc pl-5 text-xs text-muted-foreground">
          <li v-for="n in report.notes" :key="n">{{ n }}</li>
        </ul>
        <p class="text-xs text-muted-foreground">{{ t('ai.activity.dryRunNote', { auto: pct(report.autoApplyThreshold), suggest: pct(report.suggestThreshold) }) }}</p>
      </div>
    </div>

    <Dialog v-model:open="confirmOpen" :title="t('ai.activity.rerunTitle')" :description="t('ai.activity.rerunBody')" size="sm">
      <div class="grid gap-2">
        <label class="flex cursor-pointer items-start gap-2 rounded-lg border border-border p-3 text-sm has-[:checked]:border-primary has-[:checked]:bg-primary-soft">
          <input v-model="scope" type="radio" value="unlabeled" class="mt-1 accent-primary" />
          <span><span class="font-medium">{{ t('ai.activity.scopeUnlabeled') }}</span><br /><span class="text-xs text-muted-foreground">{{ t('ai.activity.scopeUnlabeledHint') }}</span></span>
        </label>
        <label class="flex cursor-pointer items-start gap-2 rounded-lg border border-border p-3 text-sm has-[:checked]:border-primary has-[:checked]:bg-primary-soft">
          <input v-model="scope" type="radio" value="all" class="mt-1 accent-primary" />
          <span><span class="font-medium">{{ t('ai.activity.scopeAll') }}</span><br /><span class="text-xs text-muted-foreground">{{ t('ai.activity.scopeAllHint') }}</span></span>
        </label>
      </div>
      <template #footer>
        <Button variant="ghost" @click="confirmOpen = false">{{ t('common.cancel') }}</Button>
        <Button :loading="rerun.isPending.value" data-testid="ai-rerun-confirm" @click="rerun.mutate()">{{ t('ai.activity.rerunConfirm') }}</Button>
      </template>
    </Dialog>
  </section>
</template>
