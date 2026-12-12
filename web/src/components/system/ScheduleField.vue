<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import { looksLikeCron, scheduleKind } from '@/lib/reliability'

/** Daily / weekly / monthly or a cron expression. */
const model = defineModel<string>({ required: true })
defineProps<{ label?: string }>()
const { t } = useI18n()
const id = useId()

const kind = computed(() => scheduleKind(model.value))
const invalid = computed(() => kind.value === 'custom' && !looksLikeCron(model.value))

function pick(e: Event) {
  const v = (e.target as HTMLSelectElement).value
  model.value = v === 'custom' ? '0 3 * * *' : v
}
</script>

<template>
  <div class="flex flex-col gap-2">
    <Label :for="id">{{ label ?? t('reliability.schedule') }}</Label>
    <div class="flex flex-wrap items-center gap-2">
      <select :id="id" class="h-9 rounded-lg border border-input bg-background px-2 text-sm" :value="kind" @change="pick">
        <option value="daily">{{ t('reliability.scheduleDaily') }}</option>
        <option value="weekly">{{ t('reliability.scheduleWeekly') }}</option>
        <option value="monthly">{{ t('reliability.scheduleMonthly') }}</option>
        <option value="custom">{{ t('reliability.scheduleCron') }}</option>
      </select>
      <Input
        v-if="kind === 'custom'"
        v-model="model"
        class="w-44 font-mono text-xs"
        :aria-label="t('reliability.scheduleCronLabel')"
        :invalid="invalid"
        spellcheck="false"
        placeholder="0 3 * * *"
      />
    </div>
    <p v-if="kind === 'custom'" :class="invalid ? 'text-xs text-destructive' : 'text-xs text-muted-foreground'">
      {{ invalid ? t('reliability.scheduleCronInvalid') : t('reliability.scheduleCronHint') }}
    </p>
  </div>
</template>
