<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'

/** Crate mark: two papers tucked into a crate. Fill follows the accent color. */
const props = defineProps<{ class?: HTMLAttributes['class']; title?: string }>()
</script>

<template>
  <svg
    viewBox="0 0 32 32"
    :class="cn('size-7 shrink-0', props.class)"
    :role="title ? 'img' : undefined"
    :aria-label="title"
    :aria-hidden="title ? undefined : true"
  >
    <rect width="32" height="32" rx="8" fill="var(--color-primary, #4f46e5)" />
    <rect x="9.2" y="6.4" width="8.4" height="11" rx="1.4" fill="#fff" fill-opacity="0.55" transform="rotate(-9 13.4 11.9)" />
    <rect x="14.4" y="6" width="8.4" height="11" rx="1.4" fill="#fff" fill-opacity="0.9" transform="rotate(7 18.6 11.5)" />
    <path d="M7 15h18v7.5a3 3 0 0 1-3 3H10a3 3 0 0 1-3-3V15Z" fill="#fff" />
    <rect x="12.5" y="17.6" width="7" height="2" rx="1" fill="var(--color-primary, #4f46e5)" />
  </svg>
</template>
