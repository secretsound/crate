<script setup lang="ts">
import { Check } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { TAG_COLORS } from '@/lib/palette'

const model = defineModel<string>({ required: true })
const { t } = useI18n()
</script>

<template>
  <div role="radiogroup" :aria-label="t('tags.color')" class="flex flex-wrap gap-2">
    <button
      v-for="c in TAG_COLORS"
      :key="c.id"
      type="button"
      role="radio"
      :aria-checked="model.toLowerCase() === c.hex"
      :aria-label="t(`colors.${c.id}`)"
      class="flex size-7 items-center justify-center rounded-full ring-offset-2 ring-offset-background transition-shadow outline-none focus-visible:ring-2 focus-visible:ring-ring"
      :class="model.toLowerCase() === c.hex && 'ring-2 ring-foreground/40'"
      :style="{ background: c.hex }"
      @click="model = c.hex"
    >
      <Check v-if="model.toLowerCase() === c.hex" class="size-3.5 text-white" stroke-width="3" />
    </button>
  </div>
</template>
