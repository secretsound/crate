<script setup lang="ts">
import { useQueryClient } from '@tanstack/vue-query'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import { spaceLabel } from '@/composables/useActiveSpace'
import { notifyError, notifySuccess } from '@/lib/notify'
import { ak, useDirectory, useSourceAccess, useSpaces } from '@/queries/access'

/** Owner and space for everything one email account, cloud source or upload link imports. */
const props = defineProps<{ kind: 'email' | 'cloud' | 'request' | 'folder'; id: string }>()
const { t } = useI18n()
const qc = useQueryClient()
const access = useSourceAccess(() => props.kind, () => props.id)
const users = useDirectory()
const spaces = useSpaces()
const owner = computed(() => access.data.value?.ownerId ?? '')
const space = computed(() => access.data.value?.spaceId ?? '')

async function save(body: { ownerId?: string | null; spaceId?: string | null }) {
  try {
    await api.sourceAccess.put(props.kind, props.id, body)
    await qc.invalidateQueries({ queryKey: ak.sourceAccess(props.kind, props.id) })
    notifySuccess(t('access.sources.saved'))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
const value = (e: Event) => (e.target as HTMLSelectElement).value || null
</script>

<template>
  <div class="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2 text-xs text-muted-foreground" :data-testid="`source-access-${kind}-${id}`">
    <label class="flex items-center gap-1.5">
      {{ t('access.sources.owner') }}
      <select :value="owner" class="h-8 rounded-lg border border-input bg-background px-2 text-xs text-foreground" @change="save({ ownerId: value($event) })">
        <option value="">{{ t('access.sources.noOwner') }}</option>
        <option v-for="u in users.data.value ?? []" :key="u.id" :value="u.id">{{ u.displayName || u.username }}</option>
      </select>
    </label>
    <label class="flex items-center gap-1.5">
      {{ t('access.sources.space') }}
      <select :value="space" class="h-8 rounded-lg border border-input bg-background px-2 text-xs text-foreground" @change="save({ spaceId: value($event) })">
        <option value="">{{ t('access.sources.ownersPersonal') }}</option>
        <option v-for="s in spaces.data.value?.items ?? []" :key="s.id" :value="s.id">{{ spaceLabel(s, t) }}</option>
      </select>
    </label>
  </div>
</template>
