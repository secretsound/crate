<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'
import LogoMark from './LogoMark.vue'

const props = withDefaults(defineProps<{ size?: 'sm' | 'md' | 'lg'; wordmark?: boolean; class?: HTMLAttributes['class'] }>(), {
  size: 'md',
  wordmark: true,
})
const mark = { sm: 'size-6', md: 'size-7', lg: 'size-11' }
const text = { sm: 'text-[15px]', md: 'text-base', lg: 'text-2xl' }
</script>

<template>
  <span :class="cn('inline-flex items-center gap-2', props.class)">
    <LogoMark :class="mark[size]" :title="wordmark ? undefined : 'Crate'" />
    <span v-if="wordmark" :class="cn('font-semibold tracking-tight text-foreground', text[size])">Crate</span>
  </span>
</template>
