<script setup lang="ts">
import { DropdownMenuItem } from 'reka-ui'
import type { HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'
import { menuItemClass, menuItemDestructiveClass } from './menu-styles'

const props = defineProps<{
  destructive?: boolean
  disabled?: boolean
  shortcut?: string
  asChild?: boolean
  class?: HTMLAttributes['class']
}>()
const emit = defineEmits<{ select: [e: Event] }>()
</script>

<template>
  <DropdownMenuItem
    :disabled="disabled"
    :as-child="asChild"
    :class="cn(menuItemClass, destructive && menuItemDestructiveClass, props.class)"
    @select="emit('select', $event)"
  >
    <slot />
    <span v-if="shortcut" class="ml-auto pl-4 text-xs text-subtle-foreground">{{ shortcut }}</span>
  </DropdownMenuItem>
</template>
