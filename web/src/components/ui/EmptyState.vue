<script setup lang="ts">
import type { Component, HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'

const props = defineProps<{
  icon?: Component
  title: string
  description?: string
  class?: HTMLAttributes['class']
}>()
</script>

<template>
  <div :class="cn('flex flex-col items-center justify-center px-6 py-16 text-center', props.class)">
    <div
      v-if="icon"
      class="mb-4 flex size-12 items-center justify-center rounded-xl border border-border bg-surface text-muted-foreground shadow-xs"
    >
      <component :is="icon" class="size-5" />
    </div>
    <h3 class="text-[15px] font-semibold tracking-tight">{{ title }}</h3>
    <p v-if="description" class="mt-1.5 max-w-sm text-sm text-muted-foreground">{{ description }}</p>
    <div v-if="$slots.default" class="mt-5 flex flex-wrap items-center justify-center gap-2"><slot /></div>
  </div>
</template>
