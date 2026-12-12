<script setup lang="ts">
import { useQueryClient } from '@tanstack/vue-query'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { SourceDefault } from '@/api'
import { spaceLabel } from '@/composables/useActiveSpace'
import { notifyError, notifySuccess } from '@/lib/notify'
import { ak, useDirectory, useSourceDefaults, useSpaces } from '@/queries/access'

/** Owner and space for the sources that have no record of their own: watched folder, WebDAV, FTP, scanners, chat bots. */
const { t } = useI18n()
const qc = useQueryClient()
const defaults = useSourceDefaults()
const users = useDirectory()
const spaces = useSpaces()
const names = ['consume', 'webdav', 'ftp', 'scanner', 'telegram'] as const

async function save(name: string, patch: SourceDefault) {
  const next: Record<string, SourceDefault> = { ...(defaults.data.value ?? {}) }
  next[name] = { ...(next[name] ?? {}), ...patch }
  try {
    await api.sourceAccess.setDefaults(next)
    await qc.invalidateQueries({ queryKey: ak.sourceDefaults })
    notifySuccess(t('access.sources.saved'))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
const value = (e: Event) => (e.target as HTMLSelectElement).value
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" data-testid="source-defaults">
    <h2 class="text-[15px] font-semibold tracking-tight">{{ t('access.sources.defaultsTitle') }}</h2>
    <p class="mt-1 text-sm text-muted-foreground">{{ t('access.sources.defaultsBody') }}</p>
    <ul class="mt-4 divide-y divide-border">
      <li v-for="n in names" :key="n" class="flex flex-wrap items-center gap-x-4 gap-y-2 py-2.5">
        <span class="w-28 text-sm font-medium">{{ t(`access.sources.names.${n}`) }}</span>
        <select
          :value="defaults.data.value?.[n]?.ownerId ?? ''"
          :aria-label="t('access.sources.owner')"
          class="h-8 rounded-lg border border-input bg-background px-2 text-xs"
          @change="save(n, { ownerId: value($event) })"
        >
          <option value="">{{ t('access.sources.noOwner') }}</option>
          <option v-for="u in users.data.value ?? []" :key="u.id" :value="u.id">{{ u.displayName || u.username }}</option>
        </select>
        <select
          :value="defaults.data.value?.[n]?.spaceId ?? ''"
          :aria-label="t('access.sources.space')"
          class="h-8 rounded-lg border border-input bg-background px-2 text-xs"
          @change="save(n, { spaceId: value($event) })"
        >
          <option value="">{{ t('access.sources.ownersPersonal') }}</option>
          <option v-for="s in spaces.data.value?.items ?? []" :key="s.id" :value="s.id">{{ spaceLabel(s, t) }}</option>
        </select>
      </li>
    </ul>
  </section>
</template>
