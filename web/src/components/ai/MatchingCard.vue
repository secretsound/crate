<script setup lang="ts">
import { Target } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AIMatching, AIMatchTargets } from '@/api/ai'
import Checkbox from '@/components/ui/Checkbox.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'

defineProps<{ disabled?: boolean }>()
const m = defineModel<AIMatching>({ required: true })
const { t } = useI18n()

const targetKeys: (keyof AIMatchTargets)[] = ['tags', 'entities', 'senders', 'kinds', 'folders']
const pct = (n: number) => `${Math.round(n * 100)}%`

function patch(change: Partial<AIMatching>) {
  m.value = { ...m.value, ...change }
}
/** The two thresholds never cross: moving one pushes the other along. */
function setAuto(v: number) {
  patch({ autoApplyThreshold: v, suggestThreshold: Math.min(m.value.suggestThreshold, v) })
}
function setSuggest(v: number) {
  patch({ suggestThreshold: v, autoApplyThreshold: Math.max(m.value.autoApplyThreshold, v) })
}
function setTarget(key: keyof AIMatchTargets, on: boolean) {
  patch({ targets: { ...m.value.targets, [key]: on } })
}

const bands = computed(() => {
  const s = Math.max(0, Math.min(1, m.value.suggestThreshold))
  const a = Math.max(s, Math.min(1, m.value.autoApplyThreshold))
  return { low: s * 100, mid: (a - s) * 100, high: (1 - a) * 100 }
})
const rangeClass = 'h-2 w-full cursor-pointer accent-primary disabled:opacity-50'
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="ai-matching-title" data-testid="ai-matching">
    <div class="flex items-start gap-3">
      <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><Target class="size-4" /></div>
      <div class="min-w-0 flex-1">
        <h2 id="ai-matching-title" class="text-[15px] font-semibold tracking-tight">{{ t('ai.matching.title') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ t('ai.matching.body') }}</p>
      </div>
    </div>

    <!-- What happens at each score -->
    <div class="mt-5" aria-hidden="true">
      <div class="flex h-2.5 overflow-hidden rounded-full bg-muted">
        <div class="bg-border-strong" :style="{ width: `${bands.low}%` }" />
        <div class="bg-warning" :style="{ width: `${bands.mid}%` }" />
        <div class="bg-success" :style="{ width: `${bands.high}%` }" />
      </div>
      <div class="mt-1.5 grid grid-cols-3 gap-2 text-[11px] text-muted-foreground">
        <span>{{ t('ai.matching.bandLow') }}</span>
        <span class="text-center">{{ t('ai.matching.bandMid') }}</span>
        <span class="text-right">{{ t('ai.matching.bandHigh') }}</span>
      </div>
    </div>

    <div class="mt-5 grid gap-5 md:grid-cols-2">
      <div class="grid gap-1.5">
        <div class="flex items-baseline justify-between">
          <Label for="ai-auto">{{ t('ai.matching.autoApply') }}</Label>
          <span class="text-sm font-medium tabular-nums" data-testid="ai-auto-value">{{ pct(m.autoApplyThreshold) }}</span>
        </div>
        <input id="ai-auto" type="range" min="0.3" max="1" step="0.01" :value="m.autoApplyThreshold" :disabled="disabled" :class="rangeClass" @input="setAuto(Number(($event.target as HTMLInputElement).value))" />
        <p class="text-xs text-muted-foreground">{{ t('ai.matching.autoApplyHint') }}</p>
      </div>
      <div class="grid gap-1.5">
        <div class="flex items-baseline justify-between">
          <Label for="ai-suggest">{{ t('ai.matching.suggest') }}</Label>
          <span class="text-sm font-medium tabular-nums" data-testid="ai-suggest-value">{{ pct(m.suggestThreshold) }}</span>
        </div>
        <input id="ai-suggest" type="range" min="0.1" max="1" step="0.01" :value="m.suggestThreshold" :disabled="disabled" :class="rangeClass" @input="setSuggest(Number(($event.target as HTMLInputElement).value))" />
        <p class="text-xs text-muted-foreground">{{ t('ai.matching.suggestHint') }}</p>
      </div>
    </div>

    <fieldset class="mt-5">
      <legend class="text-sm font-medium">{{ t('ai.matching.targets') }}</legend>
      <p class="mt-0.5 text-xs text-muted-foreground">{{ t('ai.matching.targetsHint') }}</p>
      <div class="mt-2 flex flex-wrap gap-x-5 gap-y-2">
        <label v-for="key in targetKeys" :key="key" class="inline-flex cursor-pointer items-center gap-2 text-sm">
          <Checkbox :model-value="m.targets[key]" :disabled="disabled" :aria-label="t(`ai.matching.target.${key}`)" @update:model-value="setTarget(key, $event === true)" />
          {{ t(`ai.matching.target.${key}`) }}
        </label>
      </div>
    </fieldset>

    <div class="mt-5 grid gap-4">
      <div class="flex items-center justify-between gap-3">
        <div>
          <div id="ai-lm-label" class="text-sm font-medium">{{ t('ai.matching.useLanguage') }}</div>
          <p class="text-xs text-muted-foreground">{{ t('ai.matching.useLanguageHint') }}</p>
        </div>
        <Switch :model-value="m.useLanguageModel" :disabled="disabled" aria-labelledby="ai-lm-label" @update:model-value="patch({ useLanguageModel: $event })" />
      </div>
      <div class="flex items-center justify-between gap-3">
        <div>
          <div id="ai-new-label" class="text-sm font-medium">{{ t('ai.matching.allowNew') }}</div>
          <p class="text-xs text-muted-foreground">{{ t('ai.matching.allowNewHint') }}</p>
        </div>
        <Switch :model-value="m.allowCreateNew" :disabled="disabled || !m.useLanguageModel" aria-labelledby="ai-new-label" @update:model-value="patch({ allowCreateNew: $event })" />
      </div>
      <div class="flex items-center justify-between gap-3">
        <div>
          <Label for="ai-max">{{ t('ai.matching.maxCandidates') }}</Label>
          <p class="text-xs text-muted-foreground">{{ t('ai.matching.maxCandidatesHint') }}</p>
        </div>
        <Input
          id="ai-max"
          type="number"
          min="1"
          max="30"
          class="w-20 text-right"
          :model-value="m.maxCandidates"
          :disabled="disabled || !m.useLanguageModel"
          @update:model-value="patch({ maxCandidates: Math.max(1, Math.min(30, Number($event) || 8)) })"
        />
      </div>
    </div>
  </section>
</template>
