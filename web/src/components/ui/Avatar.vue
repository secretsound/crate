<script setup lang="ts">
import { computed, type HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'
import { hashHue } from '@/lib/palette'

const props = defineProps<{ name: string; class?: HTMLAttributes['class'] }>()

const initials = computed(() => {
  const parts = props.name.trim().split(/\s+/).filter(Boolean)
  const first = parts[0]?.[0] ?? '?'
  const last = parts.length > 1 ? parts[parts.length - 1]![0] : ''
  return (first + (last ?? '')).toUpperCase()
})
const hue = computed(() => hashHue(props.name))
</script>

<template>
  <span
    :class="cn('inline-flex size-7 shrink-0 items-center justify-center rounded-full text-[11px] font-semibold', props.class)"
    :style="{ background: `oklch(0.9 0.05 ${hue})`, color: `oklch(0.35 0.08 ${hue})` }"
    aria-hidden="true"
    >{{ initials }}</span
  >
</template>
