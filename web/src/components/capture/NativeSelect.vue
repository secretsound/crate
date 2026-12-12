<script setup lang="ts" generic="T extends string | number">
import type { HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'

/** A styled native select; native keeps it accessible and fast on phones. */
const props = defineProps<{
  options: readonly { value: T; label: string }[]
  id?: string
  ariaLabel?: string
  disabled?: boolean
  class?: HTMLAttributes['class']
}>()
const model = defineModel<T>()

function onChange(e: Event) {
  const raw = (e.target as HTMLSelectElement).value
  model.value = props.options.find((o) => String(o.value) === raw)?.value
}
</script>

<template>
  <select
    :id="id"
    :value="model === undefined ? '' : String(model)"
    :aria-label="ariaLabel"
    :disabled="disabled"
    :class="
      cn(
        'h-9 w-full min-w-0 rounded-lg border border-input bg-background px-2.5 text-sm text-foreground shadow-xs',
        'focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20 focus-visible:outline-none disabled:opacity-50',
        props.class,
      )
    "
    @change="onChange"
  >
    <option v-for="o in options" :key="String(o.value)" :value="String(o.value)">{{ o.label }}</option>
  </select>
</template>
