<script setup lang="ts">
import { useQuery } from '@tanstack/vue-query'
import { ArrowLeft } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import * as api from '@/api'
import { automations, blankRule, type AutomationInput, type DryRun } from '@/api/automations'
import RuleBuilder from '@/components/automations/RuleBuilder.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Switch from '@/components/ui/Switch.vue'
import Textarea from '@/components/ui/Textarea.vue'
import { summarizeRule, type SummaryNames, type SummaryT } from '@/lib/automation-summary'
import { formatRelative } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import { useDocumentList, useLookups, queryClient } from '@/queries'
import { useAutomationMeta, useAutomationTemplates, useDestinations } from '@/queries/automations'
import { qk } from '@/queries/keys'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const id = computed(() => (typeof route.params.id === 'string' ? route.params.id : ''))
const templateId = computed(() => (typeof route.query.template === 'string' ? route.query.template : ''))

const draft = ref<AutomationInput>(blankRule())
const loaded = ref(false)
const saving = ref(false)
const documentId = ref('')
const dry = ref<DryRun | null>(null)
const testing = ref(false)

const existing = useQuery({
  queryKey: computed(() => qk.automation(id.value)),
  queryFn: () => automations.get(id.value),
  enabled: () => !!id.value,
})
const runs = useQuery({
  queryKey: computed(() => qk.automationRuns(id.value)),
  queryFn: () => automations.runs(id.value),
  enabled: () => !!id.value,
})
const templates = useAutomationTemplates()
const meta = useAutomationMeta()
const lookups = useLookups()
const dests = useDestinations()
const users = useQuery({ queryKey: qk.users, queryFn: api.users.list, staleTime: 60_000 })
const docs = useDocumentList({ sort: '-createdAt', limit: 40 })

const tr = ((key: string, values?: Record<string, string | number>) => String(t(key, values ?? {}))) as SummaryT
const names = computed<SummaryNames>(() => {
  const l = lookups.value
  const userById = new Map((users.data.value?.items ?? []).map((u) => [u.id, u.displayName || u.username]))
  const destById = new Map((dests.data.value ?? []).map((d) => [d.id, d.name]))
  const fieldByKey = new Map((meta.data.value?.fields ?? []).map((f) => [f.key, f.name]))
  return {
    tag: (id) => l.tags.byId.get(id)?.name ?? id,
    folder: (id) => l.folders.byId.get(id)?.name ?? id,
    correspondent: (id) => l.correspondents.byId.get(id)?.name ?? id,
    documentType: (id) => l.documentTypes.byId.get(id)?.name ?? id,
    user: (id) => userById.get(id) ?? id,
    destination: (id) => destById.get(id) ?? id,
    field: (key) => fieldByKey.get(key) ?? key,
  }
})
const summary = computed(() => summarizeRule(draft.value, names.value, tr))

function statusLabel(status: string) {
  if (status === 'success') return t('automations.statusSuccess')
  if (status === 'failed') return t('automations.statusFailed')
  if (status === 'skipped') return t('automations.statusSkipped')
  return status
}
const docOptions = computed(() => docs.data.value?.pages[0]?.items ?? [])

function copy<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

function apply(input: AutomationInput) {
  const conditions = copy(input.conditions ?? { op: 'and' as const, items: [] })
  draft.value = {
    name: input.name,
    description: input.description ?? '',
    enabled: input.enabled,
    trigger: copy(input.trigger),
    conditions: conditions.items?.length || conditions.field ? conditions : { op: 'and', items: [] },
    actions: input.actions?.length ? copy(input.actions) : blankRule().actions,
  }
  loaded.value = true
}

watch(
  [existing.data, templates.data, id, templateId],
  () => {
    if (id.value) {
      if (existing.data.value) apply(existing.data.value)
      return
    }
    const tpl = templates.data.value?.find((item) => item.id === templateId.value)
    if (tpl) apply({ ...tpl.rule, name: tpl.rule.name || tpl.name, description: tpl.rule.description || tpl.description })
    else if (!loaded.value) apply(blankRule())
  },
  { immediate: true },
)

async function save() {
  saving.value = true
  try {
    const saved = id.value ? await automations.update(id.value, draft.value) : await automations.create(draft.value)
    await queryClient.invalidateQueries({ queryKey: qk.automations })
    notifySuccess(t('automations.saved'))
    if (!id.value) await router.replace({ name: 'automation', params: { id: saved.id } })
  } catch (err) {
    notifyError(t('automations.save'), err)
  } finally {
    saving.value = false
  }
}

async function test() {
  testing.value = true
  dry.value = null
  try {
    dry.value = id.value
      ? await automations.test(id.value, documentId.value || undefined)
      : await automations.testDraft(draft.value, documentId.value || undefined)
  } catch (err) {
    notifyError(t('automations.runTest'), err)
  } finally {
    testing.value = false
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8 md:py-8">
    <Button variant="ghost" size="sm" class="mb-4 -ml-2" @click="router.push({ name: 'automations' })">
      <ArrowLeft /> {{ t('automations.back') }}
    </Button>

    <div v-if="id && existing.isPending.value" class="space-y-3">
      <Skeleton class="h-10 w-2/3" />
      <Skeleton class="h-40 rounded-xl" />
    </div>
    <form v-else class="flex flex-col gap-6" @submit.prevent="save">
      <PageHeader :title="id ? draft.name || t('automations.edit') : t('automations.new')">
        <label class="flex items-center gap-2 text-sm">
          <Switch v-model="draft.enabled" />
          {{ draft.enabled ? t('settings.on') : t('settings.off') }}
        </label>
      </PageHeader>

      <p v-if="templateId && !id" class="rounded-lg bg-primary-soft px-3 py-2 text-sm text-primary-text">{{ t('automations.templateBanner') }}</p>

      <div class="rounded-xl border border-border bg-muted/60 px-4 py-3">
        <p class="text-xs font-medium tracking-wide text-muted-foreground uppercase">{{ t('automations.preview') }}</p>
        <p class="mt-1 text-sm">{{ summary }}</p>
      </div>

      <div class="grid gap-4">
        <div>
          <Label for="auto-name">{{ t('automations.name') }}</Label>
          <Input id="auto-name" v-model="draft.name" class="mt-1.5" required :placeholder="t('automations.namePlaceholder')" />
        </div>
        <div>
          <Label for="auto-desc">{{ t('automations.description') }}</Label>
          <Textarea id="auto-desc" v-model="draft.description" class="mt-1.5" :placeholder="t('automations.descriptionPlaceholder')" />
        </div>
      </div>

      <RuleBuilder
        v-model="draft"
        :tags="lookups.tags.list"
        :folders="lookups.folders.list"
        :correspondents="lookups.correspondents.list"
        :document-types="lookups.documentTypes.list"
        :users="users.data.value?.items ?? []"
        :destinations="dests.data.value ?? []"
        :fields="meta.data.value?.fields ?? []"
      />

      <section class="rounded-xl border border-border bg-card p-4 shadow-xs sm:p-5" aria-labelledby="test-heading">
        <h2 id="test-heading" class="text-[15px] font-semibold tracking-tight">{{ t('automations.testWith') }}</h2>
        <div class="mt-3 flex flex-col gap-2 sm:flex-row">
          <select
            v-model="documentId"
            class="h-9 min-w-0 flex-1 rounded-lg border border-input bg-background px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20"
          >
            <option value="">{{ t('automations.pickDocument') }}</option>
            <option v-for="doc in docOptions" :key="doc.id" :value="doc.id">{{ doc.title }}</option>
          </select>
          <Button type="button" variant="secondary" :loading="testing" @click="test">{{ t('automations.runTest') }}</Button>
        </div>
        <div v-if="dry" class="mt-3 rounded-lg bg-muted px-3 py-2 text-sm">
          <p>{{ dry.matched ? t('automations.matched') : t('automations.notMatched') }}</p>
          <ul v-if="dry.actions.length" class="mt-2 space-y-1">
            <li v-for="(action, i) in dry.actions" :key="i">
              {{ action.summary || action.type }}
              <span v-if="action.error" class="text-destructive"> — {{ action.error }}</span>
              <span v-else-if="action.skipped" class="text-muted-foreground"> — {{ t('automations.statusSkipped') }}</span>
            </li>
          </ul>
          <p v-if="dry.error" class="mt-1 text-destructive">{{ dry.error }}</p>
        </div>
      </section>

      <div class="flex justify-end">
        <Button type="submit" :loading="saving">{{ t('automations.save') }}</Button>
      </div>
    </form>

    <section v-if="id" id="history" class="mt-8" aria-labelledby="runs-heading">
      <h2 id="runs-heading" class="text-[15px] font-semibold tracking-tight">{{ t('automations.runsTitle') }}</h2>
      <p v-if="!runs.data.value?.items.length" class="mt-2 text-sm text-muted-foreground">{{ t('automations.noRuns') }}</p>
      <ul v-else class="mt-3 divide-y divide-border rounded-xl border border-border bg-card">
        <li v-for="run in runs.data.value?.items" :key="run.id" class="px-4 py-3 text-sm">
          <div class="flex flex-wrap items-center gap-2">
            <Badge :variant="run.status === 'success' ? 'success' : run.status === 'failed' ? 'destructive' : 'neutral'">
              {{ statusLabel(run.status) }}
            </Badge>
            <span class="text-muted-foreground">{{ formatRelative(run.createdAt, locale) }}</span>
            <RouterLink v-if="run.documentId" :to="`/documents/${run.documentId}`" class="text-primary-text hover:underline">
              {{ run.documentTitle || t('automations.openDocument') }}
            </RouterLink>
          </div>
          <p v-if="run.error" class="mt-1 text-destructive">{{ run.error }}</p>
          <p v-else-if="run.actions.length" class="mt-1 text-muted-foreground">{{ run.actions.map((a) => a.summary).filter(Boolean).join(' · ') }}</p>
        </li>
      </ul>
    </section>
  </div>
</template>
