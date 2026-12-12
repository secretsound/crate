<script setup lang="ts">
import { ContextMenuContent, ContextMenuPortal } from 'reka-ui'
import type { HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'
import { menuContentClass } from './menu-styles'

const props = defineProps<{ class?: HTMLAttributes['class'] }>()
</script>

<template>
  <ContextMenuPortal>
    <ContextMenuContent :collision-padding="8" :class="cn(menuContentClass, props.class)">
      <slot />
    </ContextMenuContent>
  </ContextMenuPortal>
</template>
