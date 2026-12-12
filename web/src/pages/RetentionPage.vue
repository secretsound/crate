<script setup lang="ts">
import { BookMarked, CirclePlay, Info, Pencil, Plus, Trash2 } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { RetentionPolicy, RetentionPreset } from '@/api'
import PaperBadge from '@/components/capture/PaperBadge.vue'
import RetentionPolicyDialog from '@/components/capture/RetentionPolicyDialog.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Switch from '@/components/ui/Switch.vue'
import { notify, notifyError } from '@/lib/notify'
import { qk, queryClient, useMe } from '@/queries'
import {
  ck,
  useRetentionFlags,
  useRetentionPolicies,
  useRetentionPresets,
  useRetentionPreview,
  useRetentionSettings,
} from '@/queries/capture'

const { t } = useI18n()
const me = useMe()
const isAdmin = computed(() => me.data.value?.role === 'admin')

const policies = useRetentionPolicies()
const presets = useRetentionPresets()
const settings = useRetentionSettings()
const preview = useRetentionPreview()
const flags = useRetentionFlags()

const ruleOpen = ref(false)
const editing = ref<RetentionPolicy | null>(null)
const presetOpen = ref(false)
const chosenPreset = ref<RetentionPreset | null>(null)
const overwrite = ref(false)
const enableOpen = ref(false)
const understood = ref(false)
const busy = ref(false)

const enabled = computed(() => !!settings.data.value?.enabled)
const disclaimer = computed(() => settings.data.value?.disclaimer || t('capture.retention.disclaimer'))

function newRule() {
  editing.value = null
  ruleOpen.value = true
}
function editRule(p: RetentionPolicy) {
  editing.value = p
  ruleOpen.value = true
}
async function removeRule(p: RetentionPolicy) {
  try {
    await api.retention.removePolicy(p.kindId)
    await queryClient.invalidateQueries({ queryKey: ck.retention })
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

function pickPreset(p: RetentionPreset) {
  chosenPreset.value = p
  overwrite.value = false
  presetOpen.value = true
}
async function applyPreset() {
  const p = chosenPreset.value
  if (!p) return
  busy.value = true
  try {
    const r = await api.retention.applyPreset(p.id, overwrite.value)
    await queryClient.invalidateQueries({ queryKey: ck.retention })
    await queryClient.invalidateQueries({ queryKey: qk.documentTypes })
    notify(t('capture.retention.presetApplied', { created: r.created, updated: r.updated, skipped: r.skipped }))
    presetOpen.value = false
  } catch (err) {
    notifyError(t('capture.retention.saveFailed'), err)
  } finally {
    busy.value = false
  }
}

function toggle(on: boolean) {
  if (on) {
    understood.value = false
    enableOpen.value = true
  } else {
    void setEnabled(false)
  }
}
async function setEnabled(on: boolean) {
  busy.value = true
  try {
    await api.retention.setEnabled(on, on)
    await queryClient.invalidateQueries({ queryKey: ck.retention })
    enableOpen.value = false
  } catch (err) {
    notifyError(t('capture.retention.saveFailed'), err)
  } finally {
    busy.value = false
  }
}

async function runNow() {
  busy.value = true
  try {
    const r = await api.retention.run()
    await queryClient.invalidateQueries({ queryKey: ck.retention })
    await queryClient.invalidateQueries({ queryKey: qk.documents })
    await queryClient.invalidateQueries({ queryKey: qk.trash })
    notify(t('capture.retention.ran', { trashed: r.trashed, reviewed: r.reviewed, notified: r.notified }))
  } catch (err) {
    notifyError(t('capture.retention.runFailed'), err)
  } finally {
    busy.value = false
  }
}

async function keep(documentId: string) {
  try {
    await api.retention.keepFlag(documentId)
    await queryClient.invalidateQueries({ queryKey: ck.retention })
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

const fmtDate = (iso: string) => (iso ? new Date(iso).toLocaleDateString() : '')
const actionVariant = (a: string) => (a === 'trash' ? 'warning' : a === 'review' ? 'accent' : 'neutral')
</script>

<template>
  <div class="mx-auto w-full max-w-4xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('capture.retention.title')" :subtitle="t('capture.retention.subtitle')" />
    <p v-if="me.isSuccess.value && !isAdmin" class="rounded-xl border border-border bg-card p-5 text-sm text-muted-foreground">
      {{ t('capture.retention.adminOnly') }}
    </p>

    <div v-else class="flex flex-col gap-6">
      <p class="flex items-start gap-2 rounded-xl border border-border bg-surface px-4 py-3 text-sm text-muted-foreground" data-testid="retention-disclaimer">
        <Info class="mt-0.5 size-4 shrink-0" /> <span>{{ disclaimer }}</span>
      </p>

      <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="ret-status-h">
        <div class="flex items-start justify-between gap-4">
          <div class="min-w-0">
            <h2 id="ret-status-h" class="text-[15px] font-semibold tracking-tight">{{ t('capture.retention.daily') }}</h2>
            <p class="mt-1 text-sm text-muted-foreground">{{ t('capture.retention.dailyBody') }}</p>
            <p v-if="settings.data.value?.lastRun" class="mt-2 text-xs text-muted-foreground tabular-nums">
              {{
                t('capture.retention.lastRun', {
                  date: fmtDate(settings.data.value.lastRun.at),
                  trashed: settings.data.value.lastRun.trashed,
                  reviewed: settings.data.value.lastRun.reviewed,
                })
              }}
            </p>
          </div>
          <div class="flex shrink-0 items-center gap-3">
            <Button v-if="enabled" variant="outline" size="sm" :loading="busy" @click="runNow"><CirclePlay /> {{ t('capture.retention.runNow') }}</Button>
            <Switch :model-value="enabled" :aria-label="t('capture.retention.daily')" data-testid="retention-enable" @update:model-value="toggle" />
          </div>
        </div>
      </section>

      <section aria-labelledby="ret-rules-h">
        <div class="mb-2 flex items-center justify-between gap-3">
          <h2 id="ret-rules-h" class="text-sm font-semibold">{{ t('capture.retention.rules') }}</h2>
          <div class="flex gap-2">
            <Button variant="outline" size="sm" @click="presetOpen = true; chosenPreset = null"><BookMarked /> {{ t('capture.retention.presets') }}</Button>
            <Button size="sm" @click="newRule"><Plus /> {{ t('capture.retention.newRule') }}</Button>
          </div>
        </div>
        <Skeleton v-if="policies.isPending.value" class="h-20 w-full" />
        <p v-else-if="!policies.data.value?.length" class="rounded-xl border border-dashed border-border-strong px-4 py-8 text-center text-sm text-muted-foreground">
          {{ t('capture.retention.noRules') }}
        </p>
        <ul v-else class="divide-y divide-border rounded-xl border border-border bg-card" data-testid="retention-rules">
          <li v-for="p in policies.data.value" :key="p.id" class="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5">
            <div class="min-w-0">
              <p class="truncate text-sm font-medium">{{ p.kindName }}</p>
              <p class="text-xs text-muted-foreground">
                <template v-if="p.keepYears > 0">
                  {{ t('capture.retention.summary', { n: p.keepYears, basis: t(`capture.retention.basisShort.${p.basis}`) }) }}
                </template>
                <template v-else>{{ t('capture.retention.noExpiry') }}</template>
                <template v-if="p.note"> · {{ p.note }}</template>
              </p>
            </div>
            <div class="flex items-center gap-2">
              <Badge v-if="p.keepYears > 0" :variant="actionVariant(p.action)">{{ t(`capture.retention.action.${p.action}`) }}</Badge>
              <PaperBadge :status="p.paperDefault" hide-unknown />
              <Button variant="subtle" size="icon-sm" :aria-label="t('common.edit')" @click="editRule(p)"><Pencil /></Button>
              <Button variant="destructive-ghost" size="icon-sm" :aria-label="t('common.delete')" @click="removeRule(p)"><Trash2 /></Button>
            </div>
          </li>
        </ul>
      </section>

      <section aria-labelledby="ret-preview-h" class="rounded-xl border border-border bg-card p-5 shadow-xs">
        <h2 id="ret-preview-h" class="text-[15px] font-semibold tracking-tight">{{ t('capture.retention.previewTitle') }}</h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('capture.retention.previewBody') }}</p>
        <Skeleton v-if="preview.isPending.value" class="mt-4 h-16 w-full" />
        <p v-else-if="!preview.data.value?.total" class="mt-4 text-sm text-muted-foreground" data-testid="retention-none">{{ t('capture.retention.nothingDue') }}</p>
        <template v-else>
          <p class="mt-4 text-sm font-medium tabular-nums">{{ t('capture.retention.wouldAffect', { n: preview.data.value.total }) }}</p>
          <ul class="mt-2 flex flex-wrap gap-2">
            <li v-for="k in preview.data.value.kinds" :key="k.policyId" class="rounded-full border border-border px-2.5 py-0.5 text-xs">
              {{ k.kindName }} · {{ k.count }} · {{ t(`capture.retention.action.${k.action}`) }}
            </li>
          </ul>
          <div class="mt-3 overflow-x-auto">
            <table class="w-full text-left text-sm" data-testid="retention-items">
              <thead class="text-xs text-muted-foreground">
                <tr>
                  <th class="py-1.5 pr-3 font-medium">{{ t('capture.retention.colDocument') }}</th>
                  <th class="py-1.5 pr-3 font-medium">{{ t('terms.kind') }}</th>
                  <th class="py-1.5 pr-3 font-medium">{{ t('capture.retention.colDue') }}</th>
                  <th class="py-1.5 font-medium">{{ t('capture.retention.colAction') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-border">
                <tr v-for="i in preview.data.value.items" :key="i.documentId">
                  <td class="max-w-64 truncate py-1.5 pr-3">
                    <RouterLink :to="{ name: 'document', params: { id: i.documentId } }" class="hover:underline">{{ i.title }}</RouterLink>
                  </td>
                  <td class="py-1.5 pr-3 text-muted-foreground">{{ i.kindName }}</td>
                  <td class="py-1.5 pr-3 text-muted-foreground tabular-nums">{{ fmtDate(i.dueOn) }}</td>
                  <td class="py-1.5"><Badge :variant="actionVariant(i.action)">{{ t(`capture.retention.action.${i.action}`) }}</Badge></td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-if="preview.data.value.truncated" class="mt-2 text-xs text-muted-foreground">{{ t('capture.retention.truncated') }}</p>
        </template>
      </section>

      <section v-if="flags.data.value?.length" aria-labelledby="ret-flags-h">
        <h2 id="ret-flags-h" class="mb-2 text-sm font-semibold">{{ t('capture.retention.flagged') }}</h2>
        <ul class="divide-y divide-border rounded-xl border border-border bg-card">
          <li v-for="f in flags.data.value" :key="f.documentId" class="flex items-center justify-between gap-3 px-4 py-2.5">
            <div class="min-w-0">
              <RouterLink :to="{ name: 'document', params: { id: f.documentId } }" class="block truncate text-sm font-medium hover:underline">{{ f.title }}</RouterLink>
              <p class="text-xs text-muted-foreground">{{ f.kindName }} · {{ t('capture.retention.dueOn', { date: fmtDate(f.dueOn) }) }}</p>
            </div>
            <Button variant="outline" size="sm" @click="keep(f.documentId)">{{ t('capture.retention.keep') }}</Button>
          </li>
        </ul>
      </section>
    </div>

    <RetentionPolicyDialog v-model:open="ruleOpen" :policy="editing" />

    <Dialog v-model:open="presetOpen" :title="t('capture.retention.presets')" :description="t('capture.retention.presetsBody')" size="lg">
      <div v-if="!chosenPreset" class="grid gap-2 sm:grid-cols-3">
        <button
          v-for="p in presets.data.value ?? []"
          :key="p.id"
          type="button"
          class="rounded-xl border border-border p-4 text-left transition-colors hover:border-border-strong focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          @click="pickPreset(p)"
        >
          <p class="text-sm font-semibold">{{ p.name }}</p>
          <p class="mt-1 text-xs text-muted-foreground">{{ t('capture.retention.presetRules', { n: p.rules.length }) }}</p>
        </button>
      </div>
      <div v-else class="flex flex-col gap-3">
        <h3 class="text-sm font-semibold">{{ chosenPreset.name }}</h3>
        <p class="rounded-lg bg-muted px-3 py-2 text-xs text-muted-foreground">{{ chosenPreset.disclaimer }}</p>
        <ul class="divide-y divide-border rounded-lg border border-border text-sm">
          <li v-for="r in chosenPreset.rules" :key="r.kind" class="flex items-center justify-between gap-3 px-3 py-1.5">
            <span class="min-w-0 truncate">{{ r.kind }}</span>
            <span class="shrink-0 text-xs text-muted-foreground tabular-nums">
              {{ r.keepYears > 0 ? t('capture.retention.summary', { n: r.keepYears, basis: t(`capture.retention.basisShort.${r.basis}`) }) : t('capture.retention.noExpiry') }}
            </span>
          </li>
        </ul>
        <div class="flex items-center gap-2">
          <Checkbox id="preset-over" v-model="overwrite" />
          <Label for="preset-over">{{ t('capture.retention.overwrite') }}</Label>
        </div>
      </div>
      <template #footer>
        <Button variant="ghost" @click="chosenPreset ? (chosenPreset = null) : (presetOpen = false)">{{ chosenPreset ? t('common.back') : t('common.cancel') }}</Button>
        <Button v-if="chosenPreset" :loading="busy" @click="applyPreset">{{ t('capture.retention.applyPreset') }}</Button>
      </template>
    </Dialog>

    <Dialog v-model:open="enableOpen" :title="t('capture.retention.enableTitle')" :description="t('capture.retention.enableBody')" size="md">
      <div class="flex flex-col gap-3 text-sm">
        <ul class="list-disc space-y-1 pl-5 text-muted-foreground">
          <li>{{ t('capture.retention.enable1') }}</li>
          <li>{{ t('capture.retention.enable2') }}</li>
          <li>{{ t('capture.retention.enable3') }}</li>
        </ul>
        <p v-if="preview.data.value?.total" class="font-medium tabular-nums">{{ t('capture.retention.wouldAffect', { n: preview.data.value.total }) }}</p>
        <div class="flex items-center gap-2">
          <Checkbox id="ret-understood" v-model="understood" />
          <Label for="ret-understood">{{ t('capture.retention.understood') }}</Label>
        </div>
      </div>
      <template #footer>
        <Button variant="ghost" @click="enableOpen = false">{{ t('common.cancel') }}</Button>
        <Button :disabled="!understood" :loading="busy" data-testid="retention-confirm" @click="setEnabled(true)">{{ t('capture.retention.enable') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
