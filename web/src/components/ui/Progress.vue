<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'

const props = defineProps<{
  value: number | null
  tone?: 'primary' | 'success' | 'destructive'
  label?: string
  class?: HTMLAttributes['class']
}>()
</script>

<template>
  <div
    role="progressbar"
    :aria-label="label"
    :aria-valuemin="0"
    :aria-valuemax="100"
    :aria-valuenow="value === null ? undefined : Math.round(value * 100)"
    :class="cn('relative h-1 w-full overflow-hidden rounded-full bg-muted', props.class)"
  >
    <div
      v-if="value !== null"
      class="h-full rounded-full transition-[width] duration-200 ease-out"
      :class="{
        'bg-primary': !tone || tone === 'primary',
        'bg-success': tone === 'success',
        'bg-destructive': tone === 'destructive',
      }"
      :style="{ width: `${Math.max(2, Math.min(100, value * 100))}%` }"
    />
    <div v-else class="absolute inset-y-0 w-1/3 animate-[indeterminate_1.2s_ease-in-out_infinite] rounded-full bg-primary" />
  </div>
</template>

<style>
@keyframes indeterminate {
  0% {
    left: -33%;
  }
  100% {
    left: 100%;
  }
}
</style>
