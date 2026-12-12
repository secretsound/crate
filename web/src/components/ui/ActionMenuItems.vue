<script setup lang="ts">
import { ContextMenuItem, ContextMenuSeparator, DropdownMenuItem, DropdownMenuSeparator } from 'reka-ui'
import { computed } from 'vue'
import { cn } from '@/lib/utils'
import type { MenuAction } from './actions'
import { menuItemClass, menuItemDestructiveClass, menuSeparatorClass } from './menu-styles'

const props = defineProps<{ items: MenuAction[]; kind: 'dropdown' | 'context' }>()
const Item = computed(() => (props.kind === 'context' ? ContextMenuItem : DropdownMenuItem))
const Separator = computed(() => (props.kind === 'context' ? ContextMenuSeparator : DropdownMenuSeparator))
</script>

<template>
  <template v-for="(item, i) in items" :key="item.id">
    <component :is="Separator" v-if="item.separatorBefore && i > 0" :class="menuSeparatorClass" />
    <component
      :is="Item"
      :disabled="item.disabled"
      :class="cn(menuItemClass, item.destructive && menuItemDestructiveClass)"
      @select="item.onSelect()"
    >
      <component :is="item.icon" v-if="item.icon" />
      <span class="truncate">{{ item.label }}</span>
      <span v-if="item.shortcut" class="ml-auto pl-4 text-xs text-subtle-foreground">{{ item.shortcut }}</span>
    </component>
  </template>
</template>
