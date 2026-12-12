<script setup lang="ts">
import { ArrowUpRight, RefreshCw } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { reliability, type SystemConfig } from '@/api'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { formatRelative } from '@/lib/format'
import { notifyError } from '@/lib/notify'
import { configToWrite } from '@/lib/reliability'
import { queryClient } from '@/queries'
import { rk, useUpdateStatus } from '@/queries/reliability'
import SystemCard from './SystemCard.vue'

const props = defineProps<{ config: SystemConfig }>()
const { t, locale } = useI18n()
const status = useUpdateStatus()
const s = computed(() => status.data.value)
const checking = ref(false)

const enabled = computed({
  get: () => props.config.updates.enabled,
  async set(v: boolean) {
    try {
      await reliability.saveConfig(configToWrite(props.config, { updates: { enabled: v } }))
      await Promise.all([queryClient.invalidateQueries({ queryKey: rk.config }), queryClient.invalidateQueries({ queryKey: rk.updates })])
      if (v) await check()
    } catch (err) {
      notifyError(t('toasts.updateFailed'), err)
    }
  },
})

async function check() {
  checking.value = true
  try {
    queryClient.setQueryData(rk.updates, await reliability.checkUpdates())
    await queryClient.invalidateQueries({ queryKey: rk.health })
  } catch (err) {
    notifyError(t('reliability.updateCheckFailed'), err)
  } finally {
    checking.value = false
  }
}
</script>

<template>
  <SystemCard v-if="s?.available" :title="t('reliability.updateTitle')" :description="t('reliability.updateBody')">
    <template #actions>
      <Badge v-if="s.updateAvailable" variant="accent">{{ t('reliability.updateAvailableBadge', { version: s.latest }) }}</Badge>
      <Button v-if="s.enabled" size="sm" variant="outline" :loading="checking" @click="check"><RefreshCw /> {{ t('reliability.updateCheck') }}</Button>
    </template>

    <div class="flex items-center justify-between gap-3">
      <div class="min-w-0">
        <Label for="update-enabled">{{ t('reliability.updateEnable') }}</Label>
        <p class="text-xs text-muted-foreground">{{ t('reliability.updatePrivacy', { source: s.source }) }}</p>
      </div>
      <Switch id="update-enabled" v-model="enabled" />
    </div>

    <div v-if="s.enabled" class="mt-4 rounded-lg border border-border p-3 text-sm" data-testid="update-status">
      <p v-if="s.updateAvailable" class="font-medium">
        {{ t('reliability.updateNew', { latest: s.latest, current: s.current }) }}
        <a v-if="s.url" :href="s.url" target="_blank" rel="noopener noreferrer" class="ml-1 inline-flex items-center gap-0.5 text-primary-text hover:underline">
          {{ t('reliability.updateNotes') }} <ArrowUpRight class="size-3.5" />
        </a>
      </p>
      <p v-else-if="s.checkedAt && !s.error">{{ t('reliability.updateCurrent', { current: s.current }) }}</p>
      <p v-else-if="!s.error" class="text-muted-foreground">{{ t('reliability.updateNotChecked') }}</p>
      <p v-if="s.error" class="text-destructive">{{ t('reliability.updateError', { error: s.error }) }}</p>
      <p v-if="s.checkedAt" class="mt-1 text-xs text-muted-foreground">{{ t('reliability.updateChecked', { when: formatRelative(s.checkedAt, locale) }) }}</p>
      <p v-if="s.updateAvailable" class="mt-1 text-xs text-muted-foreground">{{ t('reliability.updateManual') }}</p>
    </div>
  </SystemCard>
</template>
