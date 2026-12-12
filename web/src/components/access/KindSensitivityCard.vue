<script setup lang="ts">
import { useQueryClient } from '@tanstack/vue-query'
import { useI18n } from 'vue-i18n'
import { kindDefaults, type Sensitivity } from '@/api'
import { notifyError, notifySuccess } from '@/lib/notify'
import { qk, useDocumentTypes } from '@/queries'

/** Default sensitivity per kind (Medical, IDs, ...): applied to new documents of that kind. */
const { t } = useI18n()
const qc = useQueryClient()
const kinds = useDocumentTypes()
const levels: Sensitivity[] = ['normal', 'sensitive', 'secret']

async function set(id: string, e: Event) {
  try {
    await kindDefaults.set(id, (e.target as HTMLSelectElement).value as Sensitivity)
    await qc.invalidateQueries({ queryKey: qk.documentTypes })
    notifySuccess(t('access.kindDefaults.saved'))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
</script>

<template>
  <section v-if="kinds.data.value?.length" class="mx-auto mt-6 w-full max-w-3xl px-4 md:px-8" data-testid="kind-sensitivity">
    <div class="rounded-xl border border-border bg-card p-5 shadow-xs">
      <h2 class="text-[15px] font-semibold tracking-tight">{{ t('access.kindDefaults.title') }}</h2>
      <p class="mt-1 text-sm text-muted-foreground">{{ t('access.kindDefaults.body') }}</p>
      <ul class="mt-3 divide-y divide-border">
        <li v-for="k in kinds.data.value" :key="k.id" class="flex items-center gap-3 py-2">
          <span class="min-w-0 flex-1 truncate text-sm">{{ k.name }}</span>
          <select
            :value="k.defaultSensitivity ?? 'normal'"
            :aria-label="t('access.kindDefaults.for', { name: k.name })"
            class="h-8 rounded-lg border border-input bg-background px-2 text-sm"
            @change="set(k.id, $event)"
          >
            <option v-for="l in levels" :key="l" :value="l">{{ t(`access.sensitivity.${l}`) }}</option>
          </select>
        </li>
      </ul>
    </div>
  </section>
</template>
