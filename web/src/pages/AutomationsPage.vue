<script setup lang="ts">
import { CalendarClock, Newspaper, Plus, Receipt, TriangleAlert, Users, Workflow } from '@lucide/vue'
import { computed, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ApiError } from '@/api'
import { automations, type AutomationRule } from '@/api/automations'
import PageHeader from '@/components/common/PageHeader.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Switch from '@/components/ui/Switch.vue'
import { summarizeRule, type SummaryNames, type SummaryT } from '@/lib/automation-summary'
import { formatRelative } from '@/lib/format'
import { notifyError, notifySuccess, notifyUndo } from '@/lib/notify'
import { useLookups, queryClient } from '@/queries'
import { useAutomationMeta, useAutomationTemplates, useAutomations, useDestinations } from '@/queries/automations'
import { qk } from '@/queries/keys'
import { useQuery } from '@tanstack/vue-query'
import * as api from '@/api'

const { t, locale } = useI18n()
const router = useRouter()
const list = useAutomations()
const templates = useAutomationTemplates()
const meta = useAutomationMeta()
const lookups = useLookups()
const dests = useDestinations()
const users = useQuery({ queryKey: qk.users, queryFn: api.users.list, staleTime: 60_000 })

const tr = ((key: string, values?: Record<string, string | number>) => String(t(key, values ?? {}))) as SummaryT

const names = computed<SummaryNames>(() => {
  const l = lookups.value
  const userById = new Map((users.data.value?.items ?? []).map((u) => [u.id, u.displayName || u.username]))
  const destById = new Map((dests.data.value ?? []).map((d) => [d.id, d.name]))
  const fieldByKey = new Map((meta.data.value?.fields ?? []).map((f) => [f.key, f.name]))
  fieldByKey.set('documentDate', t('automations.documentDate'))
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

function sentence(rule: AutomationRule) {
  return summarizeRule(rule, names.value, tr)
}

const icons: Record<string, Component> = {
  'calendar-clock': CalendarClock,
  receipt: Receipt,
  users: Users,
  'triangle-alert': TriangleAlert,
  newspaper: Newspaper,
}

const forbidden = computed(() => list.error.value instanceof ApiError && list.error.value.status === 403)

async function toggle(rule: AutomationRule, enabled: boolean) {
  const prev = rule.enabled
  rule.enabled = enabled
  try {
    await automations.patch(rule.id, { enabled })
    await queryClient.invalidateQueries({ queryKey: qk.automations })
  } catch (err) {
    rule.enabled = prev
    notifyError(t('automations.saved'), err)
  }
}

async function remove(rule: AutomationRule) {
  const body = {
    name: rule.name,
    description: rule.description,
    enabled: rule.enabled,
    trigger: rule.trigger,
    conditions: rule.conditions,
    actions: rule.actions,
  }
  try {
    await automations.remove(rule.id)
    await queryClient.invalidateQueries({ queryKey: qk.automations })
    notifyUndo(t('automations.deleted'), () => {
      void automations.create(body).then(() => queryClient.invalidateQueries({ queryKey: qk.automations }))
    })
  } catch (err) {
    notifyError(t('common.delete'), err)
  }
}

function statusLabel(status: string) {
  if (status === 'success') return t('automations.statusSuccess')
  if (status === 'failed') return t('automations.statusFailed')
  if (status === 'skipped') return t('automations.statusSkipped')
  return status
}

function statusVariant(status: string) {
  if (status === 'success') return 'success' as const
  if (status === 'failed') return 'destructive' as const
  return 'neutral' as const
}
</script>

<template>
  <div class="mx-auto w-full max-w-4xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('automations.title')" :subtitle="t('automations.subtitle')">
      <Button variant="outline" @click="router.push({ name: 'destinations' })">{{ t('automations.destinations') }}</Button>
      <Button @click="router.push({ name: 'automation-new' })"><Plus /> {{ t('automations.new') }}</Button>
    </PageHeader>

    <EmptyState
      v-if="forbidden"
      :icon="Workflow"
      :title="t('automations.forbidden')"
      :description="t('automations.forbidden')"
    />
    <div v-else-if="list.isPending.value" class="space-y-3">
      <Skeleton v-for="i in 3" :key="i" class="h-28 rounded-xl" />
    </div>
    <EmptyState
      v-else-if="list.isError.value"
      :icon="Workflow"
      :title="t('automations.loadFailed')"
      :description="t('errors.generic')"
    />
    <EmptyState
      v-else-if="!list.data.value?.length"
      :icon="Workflow"
      :title="t('automations.emptyTitle')"
      :description="t('automations.emptyBody')"
    >
      <Button @click="router.push({ name: 'automation-new' })"><Plus /> {{ t('automations.new') }}</Button>
    </EmptyState>
    <ul v-else class="flex flex-col gap-3">
      <li v-for="rule in list.data.value" :key="rule.id" class="rounded-xl border border-border bg-card p-4 shadow-xs">
        <div class="flex items-start gap-3">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="text-[15px] font-semibold tracking-tight">{{ rule.name }}</h2>
              <Badge v-if="rule.lastRunStatus" :variant="statusVariant(rule.lastRunStatus)">
                {{ statusLabel(rule.lastRunStatus) }}
              </Badge>
            </div>
            <p class="mt-1 text-sm text-muted-foreground">{{ sentence(rule) }}</p>
            <p class="mt-2 text-xs text-subtle-foreground">
              {{ rule.lastRunAt ? t('automations.lastRun', { when: formatRelative(rule.lastRunAt, locale) }) : t('automations.neverRun') }}
            </p>
          </div>
          <Switch :model-value="rule.enabled" :aria-label="rule.name" @update:model-value="toggle(rule, $event === true)" />
        </div>
        <div class="mt-3 flex flex-wrap gap-2">
          <Button size="sm" variant="secondary" @click="router.push({ name: 'automation', params: { id: rule.id } })">{{ t('automations.edit') }}</Button>
          <Button
            size="sm"
            variant="ghost"
            @click="
              automations
                .run(rule.id)
                .then(() => notifySuccess(t('automations.queued')))
                .catch((err) => notifyError(t('automations.runNow'), err))
            "
          >
            {{ t('automations.runNow') }}
          </Button>
          <Button size="sm" variant="destructive-ghost" @click="remove(rule)">{{ t('common.delete') }}</Button>
        </div>
      </li>
    </ul>

    <section class="mt-10" aria-labelledby="templates-heading">
      <h2 id="templates-heading" class="text-[15px] font-semibold tracking-tight">{{ t('automations.templatesTitle') }}</h2>
      <p class="mt-1 text-sm text-muted-foreground">{{ t('automations.templatesBody') }}</p>
      <div v-if="templates.isPending.value" class="mt-4 grid gap-3 sm:grid-cols-2">
        <Skeleton v-for="i in 4" :key="i" class="h-32 rounded-xl" />
      </div>
      <ul v-else class="mt-4 grid gap-3 sm:grid-cols-2">
        <li v-for="tpl in templates.data.value" :key="tpl.id" class="flex flex-col rounded-xl border border-border bg-card p-4 shadow-xs">
          <div class="mb-3 flex size-9 items-center justify-center rounded-lg bg-primary-soft text-primary-text">
            <component :is="icons[tpl.icon] ?? Workflow" class="size-4" />
          </div>
          <h3 class="text-sm font-semibold">{{ tpl.name }}</h3>
          <p class="mt-1 flex-1 text-sm text-muted-foreground">{{ tpl.description }}</p>
          <Button class="mt-3 self-start" size="sm" variant="secondary" @click="router.push({ name: 'automation-new', query: { template: tpl.id } })">
            {{ t('automations.useTemplate') }}
          </Button>
        </li>
      </ul>
    </section>
  </div>
</template>
