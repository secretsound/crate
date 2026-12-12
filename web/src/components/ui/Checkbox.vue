<script setup lang="ts">
import { CheckboxIndicator, CheckboxRoot } from 'reka-ui'
import { Check, Minus } from '@lucide/vue'
import type { HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'

const props = defineProps<{ id?: string; disabled?: boolean; class?: HTMLAttributes['class']; ariaLabel?: string }>()
const model = defineModel<boolean | 'indeterminate'>({ default: false })
</script>

<template>
  <CheckboxRoot
    :id="id"
    v-model="model"
    :disabled="disabled"
    :aria-label="ariaLabel"
    :class="
      cn(
        'peer inline-flex size-4 shrink-0 items-center justify-center rounded-[5px] border border-border-strong bg-background shadow-xs transition-colors',
        'data-[state=checked]:border-primary data-[state=checked]:bg-primary data-[state=checked]:text-primary-foreground',
        'data-[state=indeterminate]:border-primary data-[state=indeterminate]:bg-primary data-[state=indeterminate]:text-primary-foreground',
        'disabled:opacity-50',
        props.class,
      )
    "
  >
    <CheckboxIndicator>
      <Minus v-if="model === 'indeterminate'" class="size-3" stroke-width="3" />
      <Check v-else class="size-3" stroke-width="3" />
    </CheckboxIndicator>
  </CheckboxRoot>
</template>
