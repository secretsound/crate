<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { reliability } from '@/api'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { notifyError } from '@/lib/notify'
import { configToWrite } from '@/lib/reliability'
import { queryClient } from '@/queries'
import { rk, useSystemConfig, useUpdateStatus } from '@/queries/reliability'

/** Opt-in for the daily update check, shown once at the end of the setup wizard. */
const { t } = useI18n()
const config = useSystemConfig()
const status = useUpdateStatus()

async function toggle(on: boolean) {
  if (!config.data.value) return
  try {
    await reliability.saveConfig(configToWrite(config.data.value, { updates: { enabled: on } }))
    await Promise.all([queryClient.invalidateQueries({ queryKey: rk.config }), queryClient.invalidateQueries({ queryKey: rk.updates })])
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
</script>

<template>
  <div v-if="status.data.value?.available && config.data.value" class="w-full rounded-lg border border-border p-3 text-left" data-testid="setup-updates">
    <div class="flex items-center justify-between gap-3">
      <Label for="setup-updates">{{ t('reliability.updateEnable') }}</Label>
      <Switch id="setup-updates" :model-value="config.data.value.updates.enabled" @update:model-value="toggle" />
    </div>
    <p class="mt-1 text-xs text-muted-foreground">{{ t('reliability.updatePrivacy', { source: status.data.value.source }) }}</p>
  </div>
</template>
