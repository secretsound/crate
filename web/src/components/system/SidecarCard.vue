<script setup lang="ts">
import { FolderSync } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { reliability, type SystemConfig } from '@/api'
import Button from '@/components/ui/Button.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { formatNumber, formatRelative } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import { configToWrite } from '@/lib/reliability'
import { queryClient } from '@/queries'
import { rk, useSidecars } from '@/queries/reliability'
import SystemCard from './SystemCard.vue'

const props = defineProps<{ config: SystemConfig }>()
const { t, locale } = useI18n()
const state = useSidecars()
const s = computed(() => state.data.value)
const rebuilding = ref(false)

const enabled = computed({
  get: () => props.config.sidecars.enabled,
  async set(v: boolean) {
    try {
      await reliability.saveConfig(configToWrite(props.config, { sidecars: { enabled: v } }))
      await Promise.all([queryClient.invalidateQueries({ queryKey: rk.config }), queryClient.invalidateQueries({ queryKey: rk.sidecars })])
    } catch (err) {
      notifyError(t('toasts.updateFailed'), err)
    }
  },
})

async function rebuild() {
  rebuilding.value = true
  try {
    const next = await reliability.rebuildSidecars()
    queryClient.setQueryData(rk.sidecars, next)
    const r = next.lastRebuild
    notifySuccess(r ? t('reliability.sidecarRebuilt', { written: r.written, removed: r.removed }) : t('reliability.saved'))
  } catch (err) {
    notifyError(t('reliability.sidecarRebuildFailed'), err)
  } finally {
    rebuilding.value = false
  }
}
</script>

<template>
  <SystemCard :title="t('reliability.sidecarTitle')" :description="t('reliability.sidecarBody')">
    <template #actions>
      <Button size="sm" variant="outline" :disabled="!config.sidecars.enabled" :loading="rebuilding || s?.running" @click="rebuild">
        <FolderSync /> {{ t('reliability.sidecarRebuild') }}
      </Button>
    </template>
    <div class="flex items-center justify-between gap-3">
      <Label for="sidecar-enabled">{{ t('reliability.sidecarEnable') }}</Label>
      <Switch id="sidecar-enabled" v-model="enabled" />
    </div>
    <dl v-if="s && config.sidecars.enabled" class="mt-4 grid gap-3 text-sm sm:grid-cols-3" data-testid="sidecar-stats">
      <div class="min-w-0 sm:col-span-3">
        <dt class="text-xs text-muted-foreground">{{ t('reliability.sidecarFolder') }}</dt>
        <dd class="truncate font-mono text-xs" :title="s.root">{{ s.root }}</dd>
      </div>
      <div>
        <dt class="text-xs text-muted-foreground">{{ t('reliability.sidecarFiles') }}</dt>
        <dd class="font-medium tabular">{{ formatNumber(s.files, locale) }}</dd>
      </div>
      <div>
        <dt class="text-xs text-muted-foreground">{{ t('reliability.sidecarLastWrite') }}</dt>
        <dd class="font-medium">{{ s.lastWritten ? formatRelative(s.lastWritten, locale) : '–' }}</dd>
      </div>
      <div v-if="s.lastRebuild">
        <dt class="text-xs text-muted-foreground">{{ t('reliability.sidecarLastRebuild') }}</dt>
        <dd class="font-medium" :class="s.lastRebuild.failed ? 'text-destructive' : ''">
          {{ s.lastRebuild.failed ? t('reliability.sidecarFailed', { count: s.lastRebuild.failed }) : formatRelative(s.lastRebuild.at, locale) }}
        </dd>
      </div>
    </dl>
    <p class="mt-3 text-xs text-muted-foreground">{{ t('reliability.sidecarHint') }}</p>
  </SystemCard>
</template>
