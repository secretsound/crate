<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { reliability, type SystemConfig } from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { notifyError, notifySuccess } from '@/lib/notify'
import { configToWrite } from '@/lib/reliability'
import { queryClient } from '@/queries'
import { rk } from '@/queries/reliability'
import SystemCard from './SystemCard.vue'

const props = defineProps<{ config: SystemConfig }>()
const { t } = useI18n()
const token = ref('')
const saving = ref(false)

async function save(patch: { enabled: boolean; token?: string; clearToken?: boolean }) {
  saving.value = true
  try {
    await reliability.saveConfig(configToWrite(props.config, { metrics: patch }))
    await queryClient.invalidateQueries({ queryKey: rk.config })
    token.value = ''
    notifySuccess(t('reliability.saved'))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <SystemCard :title="t('reliability.metricsTitle')" :description="t('reliability.metricsBody')">
    <div class="space-y-4">
      <div class="flex items-center justify-between gap-3">
        <Label for="metrics-enabled">{{ t('reliability.metricsEnable') }}</Label>
        <Switch id="metrics-enabled" :model-value="config.metrics.enabled" @update:model-value="save({ enabled: $event })" />
      </div>
      <template v-if="config.metrics.enabled">
        <p class="text-xs text-muted-foreground">
          {{ t('reliability.metricsEndpoint') }} <code class="rounded bg-muted px-1 py-0.5 font-mono">/metrics</code>
        </p>
        <div class="space-y-1.5">
          <Label for="metrics-token">{{ t('reliability.metricsToken') }}</Label>
          <div class="flex gap-2">
            <Input id="metrics-token" v-model="token" type="password" autocomplete="off" :placeholder="config.metrics.tokenSet ? t('reliability.secretSet') : t('common.optional')" />
            <Button variant="outline" :disabled="!token" :loading="saving" @click="save({ enabled: true, token })">{{ t('common.save') }}</Button>
            <Button v-if="config.metrics.tokenSet" variant="subtle" @click="save({ enabled: true, clearToken: true })">{{ t('reliability.clear') }}</Button>
          </div>
          <p class="text-xs" :class="config.metrics.tokenSet ? 'text-muted-foreground' : 'text-warning'">
            {{ config.metrics.tokenSet ? t('reliability.metricsTokenSet') : t('reliability.metricsNoToken') }}
          </p>
        </div>
      </template>
    </div>
  </SystemCard>
</template>
